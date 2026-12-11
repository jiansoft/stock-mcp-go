// Package stock 的 get_institutional_cost 工具:外資、投信、自營商的買超均價。
//
// 資料來自 stock_rust Data API 的 GET /api/v1/stocks/{symbol}/institutional-cost;沒有法人實際
// 成交價,以淨買賣超當日的成交均價依張數加權近似,價格未還原除權息。
package stock

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InstitutionalCostItem 是一類法人在一個區間的買賣超(張)與均價(元)。
type InstitutionalCostItem struct {
	Investor          string   `json:"investor"`
	Window            int      `json:"window"`
	Days              int      `json:"days"`
	NetLots           int64    `json:"net_lots"`
	BuyDays           int      `json:"buy_days"`
	SellDays          int      `json:"sell_days"`
	BuyLots           int64    `json:"buy_lots"`
	BuyPrice          *float64 `json:"buy_price"`
	SellLots          int64    `json:"sell_lots"`
	SellPrice         *float64 `json:"sell_price"`
	CloseVsBuyPercent *float64 `json:"close_vs_buy_percent"`
}

// InstitutionalCostEnvelope 是 institutional-cost endpoint 的完整回應。
type InstitutionalCostEnvelope struct {
	StockSymbol  string                  `json:"stock_symbol"`
	Date         *string                 `json:"date"`
	ClosingPrice *float64                `json:"closing_price"`
	Items        []InstitutionalCostItem `json:"items"`
}

// InstitutionalCostQuerier 是 get_institutional_cost 對資料來源的需求介面;只有 *APIClient 實作。
type InstitutionalCostQuerier interface {
	InstitutionalCost(ctx context.Context, symbol string) (*InstitutionalCostEnvelope, error)
}

// InstitutionalCost 查詢法人買超均價;404 代表股票不存在。
func (c *APIClient) InstitutionalCost(ctx context.Context, symbol string) (*InstitutionalCostEnvelope, error) {
	var body InstitutionalCostEnvelope
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/institutional-cost", &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrStockNotFound
	}
	if body.Items == nil {
		body.Items = []InstitutionalCostItem{}
	}
	return &body, nil
}

// InstitutionalCostOutput 是法人買超均價 envelope 加上 MCP 中繼資料。
type InstitutionalCostOutput struct {
	DataKind   string `json:"data_kind"`
	IsRealtime bool   `json:"is_realtime"`
	Disclaimer string `json:"disclaimer"`
	*InstitutionalCostEnvelope
}

// institutionalCostToolset 綁定資料來源與記錄函式。
type institutionalCostToolset struct {
	iq   InstitutionalCostQuerier
	logf func(string, ...any)
}

// institutionalCost 執行 get_institutional_cost。
func (ts *institutionalCostToolset) institutionalCost(ctx context.Context, _ *mcp.CallToolRequest, in SymbolInput) (*mcp.CallToolResult, any, error) {
	symbol, err := normalizeSymbol(in.Symbol)
	if err != nil {
		return nil, nil, err
	}
	envelope, err := ts.iq.InstitutionalCost(ctx, symbol)
	if errors.Is(err, ErrStockNotFound) {
		return nil, nil, fmt.Errorf("查無股票 %s", symbol)
	}
	if err != nil {
		ts.logf("工具 get_institutional_cost 執行失敗:%v", err)
		return nil, nil, fmt.Errorf("%s", errInternal)
	}
	return textResult(institutionalCostSummary(envelope)), InstitutionalCostOutput{
		DataKind: "institutional_cost", IsRealtime: false, Disclaimer: AnalysisDisclaimer, InstitutionalCostEnvelope: envelope,
	}, nil
}

// institutionalCostSummary 組出給模型閱讀的文字摘要:每類法人每個區間一行。
func institutionalCostSummary(e *InstitutionalCostEnvelope) string {
	var b summaryBuilder
	if e.Date == nil {
		b.printf("%s 沒有法人籌碼資料。", e.StockSymbol)
		return b.String()
	}
	b.printf("%s 法人買超均價(截至 %s,收盤 %s;以淨買賣超日成交均價依張數加權,未還原除權息):",
		e.StockSymbol, *e.Date, displayFloat(e.ClosingPrice))
	for _, it := range e.Items {
		b.printf("\n- %s 近 %d 日(實有 %d 日):淨 %s 張;買超 %d 日 %d 張、均價 %s(收盤相對 %s);賣超 %d 日 %d 張、均價 %s",
			investorLabels[it.Investor], it.Window, it.Days, signedText(it.NetLots), it.BuyDays, it.BuyLots,
			displayFloat(it.BuyPrice), displayPercent(it.CloseVsBuyPercent), it.SellDays, it.SellLots, displayFloat(it.SellPrice))
	}
	b.printf("\n免責聲明:%s", AnalysisDisclaimer)
	return b.String()
}
