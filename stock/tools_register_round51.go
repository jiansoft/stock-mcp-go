package stock

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// addRound51Tools 註冊公開申購、持股相關係數、月份季節性、法人買超均價與多股比較工具;
// 由 [AddTools] 呼叫,資料來源有實作對應介面才註冊。
func addRound51Tools(server *mcp.Server, q Querier, logf func(format string, args ...any)) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	if pq, ok := q.(PublicOfferingsQuerier); ok {
		ts := &publicOfferingsToolset{pq: pq, logf: logf}
		registerTool(server, &mcp.Tool{
			Name:        "get_public_offerings",
			Description: "查詢新股公開申購(抽籤):申購中、即將申購與近期抽籤的承銷價、參考價、價差、重要日期與中籤率。",
			InputSchema: publicOfferingsSchema(), Annotations: readOnly,
		}, ts.publicOfferings)
	}
	if cq, ok := q.(PortfolioCorrelationQuerier); ok {
		ts := &portfolioCorrelationToolset{cq: cq, logf: logf}
		registerTool(server, &mcp.Tool{
			Name:        "get_portfolio_correlation",
			Description: "查詢個人持股報酬的相關係數、年化波動、各檔風險貢獻與分散比率。",
			InputSchema: portfolioCorrelationSchema(), Annotations: readOnly,
		}, ts.portfolioCorrelation)
	}
	if sq, ok := q.(SeasonalityQuerier); ok {
		ts := &seasonalityToolset{sq: sq, logf: logf}
		registerTool(server, &mcp.Tool{
			Name:        "get_market_seasonality",
			Description: "查詢加權指數或個股各月份的歷年平均、中位數報酬與上漲機率。",
			InputSchema: seasonalitySchema(), Annotations: readOnly,
		}, ts.seasonality)
	}
	if iq, ok := q.(InstitutionalCostQuerier); ok {
		ts := &institutionalCostToolset{iq: iq, logf: logf}
		registerTool(server, &mcp.Tool{
			Name:        "get_institutional_cost",
			Description: "查詢外資、投信、自營商近 20/60/120/240 日的買賣超張數與買超均價。",
			InputSchema: symbolOnlySchema(), Annotations: readOnly,
		}, ts.institutionalCost)
	}
	if cq, ok := q.(CompareQuerier); ok {
		ts := &compareStocksToolset{cq: cq, logf: logf}
		registerTool(server, &mcp.Tool{
			Name:        "compare_stocks",
			Description: "並排比較 2～5 檔股票的收盤、本益比、股價淨值比、ROE、估值區間與含息年化報酬。",
			InputSchema: compareStocksSchema(), Annotations: readOnly,
		}, ts.compareStocks)
	}
}
