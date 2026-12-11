// Package stock 的 get_portfolio_contribution 工具:期間內每檔持股的損益貢獻。
//
// 資料來自 stock_rust Data API 的 GET /api/v1/portfolio/contribution:每批持股以期初、期末價值
// (期間內買進用成本、賣出用賣出金額)加上期間除權息的股利計算貢獻。這是個人持股資料。
package stock

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxContributionDays 是期間上限(與 Data API 相同)。
const maxContributionDays = 3660

// ContributionStock 是單一持股的期間貢獻。
type ContributionStock struct {
	StockSymbol   string   `json:"stock_symbol"`
	Name          string   `json:"name"`
	StartValue    float64  `json:"start_value"`
	EndValue      float64  `json:"end_value"`
	Dividends     float64  `json:"dividends"`
	Contribution  float64  `json:"contribution"`
	ReturnPercent *float64 `json:"return_percent"`
	SharePercent  *float64 `json:"share_percent"`
	Sold          bool     `json:"sold"`
}

// PortfolioContributionEnvelope 是 portfolio/contribution endpoint 的完整回應。
type PortfolioContributionEnvelope struct {
	MemberID      int64               `json:"member_id"`
	From          string              `json:"from"`
	To            string              `json:"to"`
	StartValue    float64             `json:"start_value"`
	EndValue      float64             `json:"end_value"`
	Dividends     float64             `json:"dividends"`
	Contribution  float64             `json:"contribution"`
	ReturnPercent *float64            `json:"return_percent"`
	Stocks        []ContributionStock `json:"stocks"`
}

// PortfolioContributionQuerier 是 get_portfolio_contribution 對資料來源的需求介面;只有 *APIClient 實作。
type PortfolioContributionQuerier interface {
	PortfolioContribution(ctx context.Context, from, to string, memberID int64) (*PortfolioContributionEnvelope, error)
}

// PortfolioContribution 查詢持股損益貢獻;from/to 空字串用伺服器預設(近 30 天),memberID 0 為全部會員合計。
func (c *APIClient) PortfolioContribution(ctx context.Context, from, to string, memberID int64) (*PortfolioContributionEnvelope, error) {
	values := url.Values{}
	if from != "" {
		values.Set("from", from)
	}
	if to != "" {
		values.Set("to", to)
	}
	if memberID > 0 {
		values.Set("member_id", strconv.FormatInt(memberID, 10))
	}
	path := "/api/v1/portfolio/contribution"
	if len(values) > 0 {
		path += "?" + values.Encode()
	}
	var body PortfolioContributionEnvelope
	if err := c.get(ctx, path, &body); err != nil {
		return nil, err
	}
	if body.Stocks == nil {
		body.Stocks = []ContributionStock{}
	}
	return &body, nil
}

// PortfolioContributionInput 是 get_portfolio_contribution 的輸入。
type PortfolioContributionInput struct {
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	MemberID int64  `json:"member_id,omitempty"`
}

// PortfolioContributionOutput 是貢獻 envelope 加上 MCP 中繼資料。
type PortfolioContributionOutput struct {
	DataKind   string `json:"data_kind"`
	IsRealtime bool   `json:"is_realtime"`
	Disclaimer string `json:"disclaimer"`
	*PortfolioContributionEnvelope
}

// portfolioContributionSchema 描述 get_portfolio_contribution 的輸入形狀。
func portfolioContributionSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"from":      {Type: "string", Format: "date", Description: "期間起日 YYYY-MM-DD(選填;預設為迄日往前 30 天,期初價格取這天以前最後一個交易日)"},
			"to":        {Type: "string", Format: "date", Description: "期間迄日 YYYY-MM-DD(選填;預設今天;期間最長 3660 天)"},
			"member_id": {Type: "integer", Minimum: ptr(0.0), Description: "會員編號(選填;未提供或 0 為全部會員合計)"},
		},
	}
}

// portfolioContributionToolset 綁定資料來源與記錄函式。
type portfolioContributionToolset struct {
	cq   PortfolioContributionQuerier
	logf func(string, ...any)
}

// portfolioContribution 執行 get_portfolio_contribution。
func (ts *portfolioContributionToolset) portfolioContribution(ctx context.Context, _ *mcp.CallToolRequest, in PortfolioContributionInput) (*mcp.CallToolResult, any, error) {
	from, err := parseDateArg(in.From, "from")
	if err != nil {
		return nil, nil, err
	}
	to, err := parseDateArg(in.To, "to")
	if err != nil {
		return nil, nil, err
	}
	if from != nil && to != nil {
		if from.After(*to) {
			return nil, nil, fmt.Errorf("起始日期 (from) 不可晚於結束日期 (to)")
		}
		if to.Sub(*from) > maxContributionDays*24*time.Hour {
			return nil, nil, fmt.Errorf("期間不可超過 %d 天", maxContributionDays)
		}
	}
	if in.MemberID < 0 {
		return nil, nil, fmt.Errorf("member_id 不可為負數")
	}
	envelope, err := ts.cq.PortfolioContribution(ctx, formatDateArg(from), formatDateArg(to), in.MemberID)
	if err != nil {
		ts.logf("工具 get_portfolio_contribution 執行失敗:%v", err)
		return nil, nil, fmt.Errorf("%s", errInternal)
	}
	return textResult(portfolioContributionSummary(envelope)), PortfolioContributionOutput{
		DataKind: "portfolio_contribution", IsRealtime: false, Disclaimer: AnalysisDisclaimer, PortfolioContributionEnvelope: envelope,
	}, nil
}

// formatDateArg 把選填日期轉回 YYYY-MM-DD;nil 為空字串。
func formatDateArg(date *time.Time) string {
	if date == nil {
		return ""
	}
	return date.Format("2006-01-02")
}

// maxContributionLines 是摘要前後各列出的檔數;完整清單在 structuredContent。
const maxContributionLines = 5

// portfolioContributionSummary 組出給模型閱讀的文字摘要:合計與貢獻最多、拖累最多的持股。
func portfolioContributionSummary(e *PortfolioContributionEnvelope) string {
	var b summaryBuilder
	if len(e.Stocks) == 0 {
		b.printf("%s～%s 期間沒有持股,無法計算損益貢獻。", e.From, e.To)
		b.printf("\n免責聲明:%s", AnalysisDisclaimer)
		return b.String()
	}
	b.printf("持股 %s～%s 損益貢獻合計 %s(報酬 %s):期初 %s → 期末 %s,股利 %s,共 %d 檔。",
		e.From, e.To, FormatCurrencyWithUnit(&e.Contribution, CurrencyYuan), displayPercent(e.ReturnPercent),
		FormatCurrencyWithUnit(&e.StartValue, CurrencyYuan), FormatCurrencyWithUnit(&e.EndValue, CurrencyYuan),
		FormatCurrencyWithUnit(&e.Dividends, CurrencyYuan), len(e.Stocks))
	writeStocks := func(title string, stocks []ContributionStock) {
		if len(stocks) == 0 {
			return
		}
		b.printf("\n%s:", title)
		for _, s := range stocks {
			b.printf("\n- %s %s %s(報酬 %s、占合計 %s", s.StockSymbol, s.Name,
				FormatCurrencyWithUnit(&s.Contribution, CurrencyYuan), displayPercent(s.ReturnPercent), displayPercent(s.SharePercent))
			if s.Dividends != 0 {
				b.printf("、含股利 %s", FormatCurrencyWithUnit(&s.Dividends, CurrencyYuan))
			}
			if s.Sold {
				b.writeString("、期間有賣出")
			}
			b.writeString(")")
		}
	}
	var gains, losses []ContributionStock
	for _, s := range e.Stocks {
		if s.Contribution > 0 && len(gains) < maxContributionLines {
			gains = append(gains, s)
		}
	}
	for i := len(e.Stocks) - 1; i >= 0 && len(losses) < maxContributionLines; i-- {
		if e.Stocks[i].Contribution < 0 {
			losses = append(losses, e.Stocks[i])
		}
	}
	writeStocks("貢獻最多", gains)
	writeStocks("拖累最多", losses)
	b.printf("\n貢獻=期末價值−期初價值+股利;期間內買進的批次以成本為期初,賣出的批次以賣出金額為期末;股票股利以面額計。")
	b.printf("\n免責聲明:%s", AnalysisDisclaimer)
	return b.String()
}
