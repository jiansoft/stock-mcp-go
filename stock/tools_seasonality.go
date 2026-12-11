// Package stock 的 get_market_seasonality 工具:加權指數或個股的月份季節性。
//
// 資料來自 stock_rust Data API 的 GET /api/v1/market/seasonality;加權指數用月底收盤(不含息),
// 個股用日漲跌幅逐月複利(含除權息),都不含尚未結束的本月。
package stock

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SeasonalityYearValue 是某一年該月份的報酬(%)。
type SeasonalityYearValue struct {
	Year    int     `json:"year"`
	Percent float64 `json:"percent"`
}

// SeasonalityMonth 是一個月份歷年報酬的統計(%)。
type SeasonalityMonth struct {
	Month          int                  `json:"month"`
	Years          int                  `json:"years"`
	AveragePercent float64              `json:"average_percent"`
	MedianPercent  float64              `json:"median_percent"`
	PositiveRate   float64              `json:"positive_rate"`
	Best           SeasonalityYearValue `json:"best"`
	Worst          SeasonalityYearValue `json:"worst"`
}

// SeasonalityEnvelope 是 market/seasonality endpoint 的完整回應。
type SeasonalityEnvelope struct {
	Symbol       string             `json:"symbol"`
	Name         string             `json:"name"`
	Years        int                `json:"years"`
	From         *string            `json:"from"`
	To           *string            `json:"to"`
	CurrentMonth int                `json:"current_month"`
	Basis        string             `json:"basis"`
	Months       []SeasonalityMonth `json:"months"`
}

// SeasonalityQuerier 是 get_market_seasonality 對資料來源的需求介面;只有 *APIClient 實作。
type SeasonalityQuerier interface {
	Seasonality(ctx context.Context, symbol string, years int) (*SeasonalityEnvelope, error)
}

// Seasonality 查詢月份季節性;symbol 空字串為加權指數,years 0 為預設(10 年)。
func (c *APIClient) Seasonality(ctx context.Context, symbol string, years int) (*SeasonalityEnvelope, error) {
	values := url.Values{}
	if symbol != "" {
		values.Set("symbol", symbol)
	}
	if years > 0 {
		values.Set("years", strconv.Itoa(years))
	}
	path := "/api/v1/market/seasonality"
	if len(values) > 0 {
		path += "?" + values.Encode()
	}
	var body SeasonalityEnvelope
	found, err := c.getFound(ctx, path, &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrStockNotFound
	}
	if body.Months == nil {
		body.Months = []SeasonalityMonth{}
	}
	return &body, nil
}

// SeasonalityInput 是 get_market_seasonality 的輸入。
type SeasonalityInput struct {
	Symbol string `json:"symbol,omitempty"`
	Years  int    `json:"years,omitempty"`
}

// SeasonalityOutput 是季節性 envelope 加上 MCP 中繼資料。
type SeasonalityOutput struct {
	DataKind   string `json:"data_kind"`
	IsRealtime bool   `json:"is_realtime"`
	Disclaimer string `json:"disclaimer"`
	*SeasonalityEnvelope
}

// seasonalitySchema 描述 get_market_seasonality 的輸入形狀。
func seasonalitySchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"symbol": {Type: "string", Description: "股票代號(選填;省略或 TAIEX 為加權指數)"},
			"years":  {Type: "integer", Minimum: ptr(1.0), Maximum: ptr(30.0), Description: "最近幾個完整年度(1～30,預設 10)"},
		},
	}
}

// seasonalityToolset 綁定資料來源與記錄函式。
type seasonalityToolset struct {
	sq   SeasonalityQuerier
	logf func(string, ...any)
}

// seasonality 執行 get_market_seasonality。
func (ts *seasonalityToolset) seasonality(ctx context.Context, _ *mcp.CallToolRequest, in SeasonalityInput) (*mcp.CallToolResult, any, error) {
	if in.Years != 0 && (in.Years < 1 || in.Years > 30) {
		return nil, nil, fmt.Errorf("years 必須介於 1 至 30")
	}
	symbol := ""
	if raw := strings.TrimSpace(in.Symbol); raw != "" && !strings.EqualFold(raw, "TAIEX") {
		normalized, err := normalizeSymbol(raw)
		if err != nil {
			return nil, nil, err
		}
		symbol = normalized
	}
	envelope, err := ts.sq.Seasonality(ctx, symbol, in.Years)
	if errors.Is(err, ErrStockNotFound) {
		return nil, nil, fmt.Errorf("查無股票 %s", symbol)
	}
	if err != nil {
		ts.logf("工具 get_market_seasonality 執行失敗:%v", err)
		return nil, nil, fmt.Errorf("%s", errInternal)
	}
	return textResult(seasonalitySummary(envelope)), SeasonalityOutput{
		DataKind: "seasonality", IsRealtime: false, Disclaimer: AnalysisDisclaimer, SeasonalityEnvelope: envelope,
	}, nil
}

// seasonalitySummary 組出給模型閱讀的文字摘要:每月一行,本月加註。
func seasonalitySummary(e *SeasonalityEnvelope) string {
	var b summaryBuilder
	basis := "含除權息"
	if e.Basis == "price" {
		basis = "不含息"
	}
	if len(e.Months) == 0 {
		b.printf("%s %s 最近 %d 年沒有完整月份資料。", e.Symbol, e.Name, e.Years)
		return b.String()
	}
	b.printf("%s %s 月份季節性(%s～%s,%s):", e.Symbol, e.Name, displayString(e.From), displayString(e.To), basis)
	for _, m := range e.Months {
		mark := ""
		if m.Month == e.CurrentMonth {
			mark = "(本月)"
		}
		b.printf("\n- %d 月%s:%d 年平均 %s%%、中位數 %s%%、上漲機率 %s%%;最好 %d 年 %s%%、最差 %d 年 %s%%",
			m.Month, mark, m.Years, formatFloat(m.AveragePercent), formatFloat(m.MedianPercent), formatFloat(m.PositiveRate),
			m.Best.Year, formatFloat(m.Best.Percent), m.Worst.Year, formatFloat(m.Worst.Percent))
	}
	b.printf("\n免責聲明:%s", AnalysisDisclaimer)
	return b.String()
}
