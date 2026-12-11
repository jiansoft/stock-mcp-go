package stock

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// addRound52Tools 註冊持股損益貢獻工具;由 [AddTools] 呼叫,資料來源有實作對應介面才註冊。
func addRound52Tools(server *mcp.Server, q Querier, logf func(format string, args ...any)) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	if cq, ok := q.(PortfolioContributionQuerier); ok {
		ts := &portfolioContributionToolset{cq: cq, logf: logf}
		registerTool(server, &mcp.Tool{
			Name:        "get_portfolio_contribution",
			Description: "查詢個人持股在一段期間內每檔的損益貢獻(含已賣出與股利)、合計報酬,以及貢獻最多與拖累最多的持股。",
			InputSchema: portfolioContributionSchema(), Annotations: readOnly,
		}, ts.portfolioContribution)
	}
}
