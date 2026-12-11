// Package stock 的 get_portfolio_correlation 工具:個人持股報酬的相關係數與風險貢獻。
//
// 資料來自 stock_rust Data API 的 GET /api/v1/portfolio/correlation;以最近 days 個交易日的
// 日報酬(含除權息參考價)計算,持股權重為最新市值。
package stock

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CorrelationHolding 是單一持股的權重、波動與風險貢獻(%)。
type CorrelationHolding struct {
	StockSymbol             string   `json:"stock_symbol"`
	Name                    string   `json:"name"`
	WeightPercent           float64  `json:"weight_percent"`
	VolatilityPercent       float64  `json:"volatility_percent"`
	AverageCorrelation      *float64 `json:"average_correlation"`
	RiskContributionPercent float64  `json:"risk_contribution_percent"`
}

// CorrelationPair 是兩檔持股的相關係數。
type CorrelationPair struct {
	First       string  `json:"first"`
	Second      string  `json:"second"`
	Correlation float64 `json:"correlation"`
}

// PortfolioCorrelationEnvelope 是 portfolio/correlation endpoint 的完整回應;持股不足時統計欄位為 nil。
type PortfolioCorrelationEnvelope struct {
	MemberID                  int64                `json:"member_id"`
	Days                      int                  `json:"days"`
	From                      *string              `json:"from"`
	To                        *string              `json:"to"`
	Observations              int                  `json:"observations"`
	VolatilityPercent         *float64             `json:"volatility_percent"`
	WeightedVolatilityPercent *float64             `json:"weighted_volatility_percent"`
	DiversificationRatio      *float64             `json:"diversification_ratio"`
	AverageCorrelation        *float64             `json:"average_correlation"`
	Holdings                  []CorrelationHolding `json:"holdings"`
	HighPairs                 []CorrelationPair    `json:"high_pairs"`
	LowPairs                  []CorrelationPair    `json:"low_pairs"`
	Excluded                  []string             `json:"excluded"`
}

// PortfolioCorrelationQuerier 是 get_portfolio_correlation 對資料來源的需求介面;只有 *APIClient 實作。
type PortfolioCorrelationQuerier interface {
	PortfolioCorrelation(ctx context.Context, days int, memberID int64) (*PortfolioCorrelationEnvelope, error)
}

// PortfolioCorrelation 查詢持股相關係數;days 0 為預設(120),memberID 0 為全部會員合計。
func (c *APIClient) PortfolioCorrelation(ctx context.Context, days int, memberID int64) (*PortfolioCorrelationEnvelope, error) {
	values := url.Values{}
	if days > 0 {
		values.Set("days", strconv.Itoa(days))
	}
	if memberID > 0 {
		values.Set("member_id", strconv.FormatInt(memberID, 10))
	}
	path := "/api/v1/portfolio/correlation"
	if len(values) > 0 {
		path += "?" + values.Encode()
	}
	var body PortfolioCorrelationEnvelope
	if err := c.get(ctx, path, &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// PortfolioCorrelationInput 是 get_portfolio_correlation 的輸入。
type PortfolioCorrelationInput struct {
	Days     int   `json:"days,omitempty"`
	MemberID int64 `json:"member_id,omitempty"`
}

// PortfolioCorrelationOutput 是相關係數 envelope 加上 MCP 中繼資料。
type PortfolioCorrelationOutput struct {
	DataKind   string `json:"data_kind"`
	IsRealtime bool   `json:"is_realtime"`
	Disclaimer string `json:"disclaimer"`
	*PortfolioCorrelationEnvelope
}

// portfolioCorrelationSchema 描述 get_portfolio_correlation 的輸入形狀。
func portfolioCorrelationSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"days":      {Type: "integer", Minimum: ptr(40.0), Maximum: ptr(500.0), Description: "交易日數(40～500,預設 120)"},
			"member_id": {Type: "integer", Minimum: ptr(0.0), Description: "會員編號(選填;未提供或 0 為全部會員合計)"},
		},
	}
}

// portfolioCorrelationToolset 綁定資料來源與記錄函式。
type portfolioCorrelationToolset struct {
	cq   PortfolioCorrelationQuerier
	logf func(string, ...any)
}

// portfolioCorrelation 執行 get_portfolio_correlation。
func (ts *portfolioCorrelationToolset) portfolioCorrelation(ctx context.Context, _ *mcp.CallToolRequest, in PortfolioCorrelationInput) (*mcp.CallToolResult, any, error) {
	if in.Days != 0 && (in.Days < 40 || in.Days > 500) {
		return nil, nil, fmt.Errorf("days 必須介於 40 至 500")
	}
	if in.MemberID < 0 {
		return nil, nil, fmt.Errorf("member_id 不可為負數")
	}
	envelope, err := ts.cq.PortfolioCorrelation(ctx, in.Days, in.MemberID)
	if err != nil {
		ts.logf("工具 get_portfolio_correlation 執行失敗:%v", err)
		return nil, nil, fmt.Errorf("%s", errInternal)
	}
	return textResult(portfolioCorrelationSummary(envelope)), PortfolioCorrelationOutput{
		DataKind: "portfolio_correlation", IsRealtime: false, Disclaimer: AnalysisDisclaimer, PortfolioCorrelationEnvelope: envelope,
	}, nil
}

// portfolioCorrelationSummary 組出給模型閱讀的文字摘要。
func portfolioCorrelationSummary(e *PortfolioCorrelationEnvelope) string {
	var b summaryBuilder
	if e.VolatilityPercent == nil {
		b.printf("持股不足兩檔或交易日不足,無法計算相關係數(要求 %d 個交易日)。", e.Days)
		return b.String()
	}
	b.printf("持股相關係數(%s～%s,%d 個交易日):組合年化波動 %s、個股加權波動 %s、分散比率 %s、平均相關係數 %s。",
		displayString(e.From), displayString(e.To), e.Observations, displayPercent(e.VolatilityPercent),
		displayPercent(e.WeightedVolatilityPercent), displayFloat(e.DiversificationRatio), displayFloat(e.AverageCorrelation))
	b.writeString("\n風險貢獻:")
	for _, h := range e.Holdings {
		b.printf("\n- %s %s 權重 %s%%、波動 %s%%、風險貢獻 %s%%、與其他持股平均相關 %s",
			h.StockSymbol, h.Name, formatFloat(h.WeightPercent), formatFloat(h.VolatilityPercent),
			formatFloat(h.RiskContributionPercent), displayFloat(h.AverageCorrelation))
	}
	writePairs := func(title string, pairs []CorrelationPair) {
		if len(pairs) == 0 {
			return
		}
		b.printf("\n%s:", title)
		for i, p := range pairs {
			if i > 0 {
				b.writeString("、")
			}
			b.printf("%s/%s %s", p.First, p.Second, formatFloat(p.Correlation))
		}
	}
	writePairs("相關最高", e.HighPairs)
	writePairs("相關最低", e.LowPairs)
	if len(e.Excluded) > 0 {
		b.printf("\n資料不足未納入:%v", e.Excluded)
	}
	b.printf("\n免責聲明:%s", AnalysisDisclaimer)
	return b.String()
}
