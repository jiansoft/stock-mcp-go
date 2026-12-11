package stock

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 回測情境比較:同一組共用條件,每個情境覆蓋其中任何幾個參數,並排比較 2～4 個情境。

// BacktestScenarioResult 是一個情境的回測結果。
type BacktestScenarioResult struct {
	Label           string          `json:"label"`
	Overrides       string          `json:"overrides"`
	ExecutionModel  string          `json:"execution_model"`
	SlippageBps     int             `json:"slippage_bps"`
	FeeDiscount     float64         `json:"fee_discount"`
	EtfWeight       int             `json:"etf_weight"`
	RebalanceOffset int             `json:"rebalance_offset"`
	Summary         BacktestSummary `json:"summary"`
	Years           []BacktestYear  `json:"years"`
}

// ScreenBacktestCompareEnvelope 是 screen/backtest/compare endpoint 的完整回應。
type ScreenBacktestCompareEnvelope struct {
	Scenarios  []BacktestScenarioResult `json:"scenarios"`
	Disclaimer string                   `json:"disclaimer"`
}

// BacktestScenarioInput 是一個情境要覆蓋的參數,鍵為回測參數名稱,另有選填的 label;沒給的沿用共用條件。
type BacktestScenarioInput map[string]any

// baselineLabel 是沒有覆蓋任何參數、也沒取名的情境名稱。
const baselineLabel = "基準"

// scenarioExcluded 是情境不可覆蓋的參數:具名策略由共用條件指定,split 不適用於比較。
var scenarioExcluded = []string{"preset", "split"}

// ScreenBacktestCompareInput 是 compare_screen_backtests 的輸入:共用回測條件加上 2～4 個情境。
type ScreenBacktestCompareInput struct {
	ScreenBacktestInput
	Scenarios []BacktestScenarioInput `json:"scenarios"`
}

// ScreenBacktestCompareOutput 是比較 envelope 加上 MCP 分析中繼資料。
type ScreenBacktestCompareOutput struct {
	DataKind   string `json:"data_kind"`
	IsRealtime bool   `json:"is_realtime"`
	Disclaimer string `json:"disclaimer"`
	*ScreenBacktestCompareEnvelope
}

// ScreenBacktestCompareQuerier 是 compare_screen_backtests 對資料來源的需求介面;只有 *APIClient 實作。
type ScreenBacktestCompareQuerier interface {
	ScreenBacktestCompare(ctx context.Context, opt ScreenBacktestOptions, scenarios []url.Values) (*ScreenBacktestCompareEnvelope, error)
}

// ScreenBacktestCompare 查詢情境比較;每個情境的覆蓋參數編碼成一個 scenario 參數。
func (c *APIClient) ScreenBacktestCompare(ctx context.Context, opt ScreenBacktestOptions, scenarios []url.Values) (*ScreenBacktestCompareEnvelope, error) {
	values := opt.query()
	for _, scenario := range scenarios {
		values.Add("scenario", scenario.Encode())
	}
	var body ScreenBacktestCompareEnvelope
	if err := c.getBacktest(ctx, "/api/v1/stocks/screen/backtest/compare?"+values.Encode(), &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// scenarioValues 驗證一個情境並轉成覆蓋參數:套用到共用輸入後要通過與 get_screen_backtest 相同的驗證。
// 沒有覆蓋任何參數的情境就是共用條件本身(基準),只帶名稱。
func scenarioValues(base ScreenBacktestInput, scenario BacktestScenarioInput, index int) (url.Values, error) {
	values, overrides := url.Values{}, map[string]any{}
	label := ""
	for key, value := range scenario {
		if key == "label" {
			text, ok := value.(string)
			if !ok {
				return nil, fmt.Errorf("第 %d 個情境的 label 必須是文字", index+1)
			}
			label = strings.TrimSpace(text)
			continue
		}
		if slices.Contains(scenarioExcluded, key) {
			return nil, fmt.Errorf("第 %d 個情境不可覆蓋 %s", index+1, key)
		}
		text, ok := queryText(value)
		if !ok {
			return nil, fmt.Errorf("第 %d 個情境的 %s 必須是數字、文字或 true/false", index+1, key)
		}
		overrides[key] = value
		values.Set(key, text)
	}
	merged, err := overlayBacktestInput(base, overrides)
	if err != nil {
		return nil, fmt.Errorf("第 %d 個情境的參數名稱或型別不正確", index+1)
	}
	if _, err := screenBacktestOptions(merged); err != nil {
		return nil, fmt.Errorf("第 %d 個情境:%w", index+1, err)
	}
	if len([]rune(label)) > 40 {
		return nil, fmt.Errorf("第 %d 個情境的 label 不可超過 40 字", index+1)
	}
	if label == "" && len(values) == 0 {
		label = baselineLabel
	}
	if label != "" {
		values.Set("label", label)
	}
	return values, nil
}

// queryText 把 JSON 純量轉成 query string 的值;空字串、陣列、物件與 null 回 false。
func queryText(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		v = strings.TrimSpace(v)
		return v, v != ""
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(v), true
	default:
		return "", false
	}
}

// overlayBacktestInput 以 overrides(參數名稱 → JSON 值)覆蓋 base,回傳新的輸入;不認得的名稱或型別不符回錯誤。
func overlayBacktestInput(base ScreenBacktestInput, overrides map[string]any) (ScreenBacktestInput, error) {
	encoded, err := json.Marshal(base)
	if err != nil {
		return ScreenBacktestInput{}, fmt.Errorf("序列化共用條件:%w", err)
	}
	fields := map[string]any{}
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return ScreenBacktestInput{}, fmt.Errorf("解析共用條件:%w", err)
	}
	maps.Copy(fields, overrides)
	if encoded, err = json.Marshal(fields); err != nil {
		return ScreenBacktestInput{}, fmt.Errorf("序列化情境:%w", err)
	}
	var merged ScreenBacktestInput
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&merged); err != nil {
		return ScreenBacktestInput{}, fmt.Errorf("套用情境:%w", err)
	}
	return merged, nil
}

// screenBacktestCompareSchema 是共用回測條件加上 scenarios。
func screenBacktestCompareSchema() *jsonschema.Schema {
	schema := screenBacktestSchema()
	// 情境可改任何回測參數:沿用共用參數的型別與範圍,說明與預設值不重複。
	overrides := map[string]*jsonschema.Schema{
		"label": {Type: "string", MaxLength: ptr(40), Description: "情境名稱"},
	}
	for name, property := range schema.Properties {
		if !slices.Contains(scenarioExcluded, name) {
			overrides[name] = &jsonschema.Schema{
				Type: property.Type, Enum: property.Enum, Pattern: property.Pattern, MaxLength: property.MaxLength,
				Minimum: property.Minimum, Maximum: property.Maximum,
			}
		}
	}
	schema.Properties["scenarios"] = &jsonschema.Schema{
		Type:     "array",
		MinItems: ptr(2),
		MaxItems: ptr(4),
		Description: "2 至 4 個情境(必填):每個情境只寫要改的參數(意義同共用條件),其餘沿用共用條件;什麼都不改就是基準。" +
			"例如 [{label:原策略},{label:加 CANSLIM 的 C,min_eps_yoy_percent:25},{max_pe:15,limit:10}]",
		Items: &jsonschema.Schema{
			Type:                 "object",
			Properties:           overrides,
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		},
	}
	schema.Required = append(schema.Required, "scenarios")
	return schema
}

// screenBacktestCompareToolset 綁定比較資料來源與記錄函式。
type screenBacktestCompareToolset struct {
	cq   ScreenBacktestCompareQuerier
	logf func(string, ...any)
}

func (ts *screenBacktestCompareToolset) screenBacktestCompare(ctx context.Context, _ *mcp.CallToolRequest, in ScreenBacktestCompareInput) (*mcp.CallToolResult, any, error) {
	if len(in.Scenarios) < 2 || len(in.Scenarios) > 4 {
		return nil, nil, fmt.Errorf("參數 scenarios 必須有 2 到 4 個情境")
	}
	opt, err := screenBacktestOptions(in.ScreenBacktestInput)
	if err != nil {
		return nil, nil, err
	}
	scenarios := make([]url.Values, 0, len(in.Scenarios))
	for i, scenario := range in.Scenarios {
		values, err := scenarioValues(in.ScreenBacktestInput, scenario, i)
		if err != nil {
			return nil, nil, err
		}
		scenarios = append(scenarios, values)
	}
	envelope, err := ts.cq.ScreenBacktestCompare(ctx, opt, scenarios)
	if err != nil {
		return nil, nil, backtestToolError(err, "compare_screen_backtests", opt, ts.logf)
	}
	return textResult(screenBacktestCompareSummary(envelope, opt)), ScreenBacktestCompareOutput{
		DataKind: "screen_backtest_compare", IsRealtime: false, Disclaimer: AnalysisDisclaimer, ScreenBacktestCompareEnvelope: envelope,
	}, nil
}

// screenBacktestCompareSummary 組出給模型閱讀的文字摘要:各情境的關鍵指標與相對第一個情境的差異。
func screenBacktestCompareSummary(e *ScreenBacktestCompareEnvelope, opt ScreenBacktestOptions) string {
	var b summaryBuilder
	b.printf("回測情境比較:%s;共 %d 個情境,各自扣交易成本:", backtestOptionsText(opt), len(e.Scenarios))
	for i, s := range e.Scenarios {
		dd := s.Summary.DailyMaxDrawdownAfterCosts
		basis := "日頻"
		if dd == nil {
			dd, basis = s.Summary.MaxDrawdownAfterCosts, "期末"
		}
		b.printf("\n- %s(%s、滑價 %d bps、0050 %d%%):%d 期,年化 %s、夏普 %s、最大回撤 %s(%s),0050 同期年化 %s",
			s.Label, executionModelText(s.ExecutionModel), s.SlippageBps, s.EtfWeight, s.Summary.Periods,
			displayPercent(s.Summary.AnnualizedAfterCosts), displayFloat(s.Summary.SharpeRatio), displayPercent(dd), basis,
			displayPercent(s.Summary.EtfAnnualizedReturn))
		if i > 0 && e.Scenarios[0].Summary.AnnualizedAfterCosts != nil && s.Summary.AnnualizedAfterCosts != nil {
			b.printf(";年化比「%s」%+.2f 個百分點", e.Scenarios[0].Label,
				*s.Summary.AnnualizedAfterCosts-*e.Scenarios[0].Summary.AnnualizedAfterCosts)
		}
	}
	b.printf("\n過去表現不代表未來結果,亦不會自動下單。免責聲明:%s", AnalysisDisclaimer)
	return b.String()
}

// executionModelText 是成交價模型的中文說明。
func executionModelText(model string) string {
	if model == "next_open" {
		return "次日開盤成交"
	}
	return "換股日收盤成交"
}
