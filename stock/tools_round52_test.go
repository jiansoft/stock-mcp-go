// Package stock 測試第 52 輪新增的持股損益貢獻工具,以及持股歷史的資金加權報酬、指數歷史的報酬指數。
package stock

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// contributionServer 模擬 portfolio/contribution;回傳 client 與收到的 query string。
func contributionServer(t *testing.T) (*APIClient, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/portfolio/contribution" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		body := `{"member_id":0,"from":"2026-11-11","to":"2026-12-11","start_value":1000000,"end_value":1050000,"dividends":3000,"contribution":53000,"return_percent":5.3,"stocks":[` +
			`{"stock_symbol":"2330","name":"台積電","start_value":600000,"end_value":680000,"dividends":3000,"contribution":83000,"return_percent":13.83,"share_percent":156.6,"sold":false},` +
			`{"stock_symbol":"2454","name":"聯發科","start_value":100000,"end_value":100000,"dividends":0,"contribution":0,"return_percent":0,"share_percent":0,"sold":false},` +
			`{"stock_symbol":"3008","name":"大立光","start_value":300000,"end_value":270000,"dividends":0,"contribution":-30000,"return_percent":-10,"share_percent":-56.6,"sold":true}]}`
		if r.URL.Query().Get("member_id") == "9" {
			body = `{"member_id":9,"from":"2026-11-11","to":"2026-12-11","start_value":0,"end_value":0,"dividends":0,"contribution":0,"return_percent":null,"stocks":null}`
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewAPIClient(server.URL, "secret", time.Second), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(queries)
	}
}

func TestPortfolioContributionTool(t *testing.T) {
	client, queries := contributionServer(t)
	ts := &portfolioContributionToolset{cq: client, logf: silentLog}
	result, output, err := ts.portfolioContribution(t.Context(), nil, PortfolioContributionInput{})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result),
		"持股 2026-11-11～2026-12-11 損益貢獻合計 5.3 萬(報酬 5.3%)",
		"共 3 檔",
		"貢獻最多:\n- 2330 台積電 8.3 萬(報酬 13.83%、占合計 156.6%、含股利 3000 元)",
		"拖累最多:\n- 3008 大立光 -3 萬(報酬 -10%、占合計 -56.6%、期間有賣出)",
		"股票股利以面額計",
	)
	if summary := summaryOf(t, result); strings.Contains(summary, "2454") {
		t.Errorf("貢獻為 0 的不列在前後名單:%s", summary)
	}
	if out := output.(PortfolioContributionOutput); out.DataKind != "portfolio_contribution" || len(out.Stocks) != 3 {
		t.Fatalf("structured output 錯誤:%#v", out)
	}
	result, _, err = ts.portfolioContribution(t.Context(), nil, PortfolioContributionInput{From: "2026-01-05", To: "2026-12-11", MemberID: 9})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "期間沒有持股")
	if got := queries(); !slices.Equal(got, []string{"", "from=2026-01-05&member_id=9&to=2026-12-11"}) {
		t.Fatalf("query string 錯誤:%q", got)
	}
	for _, in := range []PortfolioContributionInput{
		{From: "2026/01/01"},
		{To: "bad"},
		{From: "2026-12-11", To: "2026-12-10"},
		{From: "2016-01-01", To: "2026-12-11"},
		{MemberID: -1},
	} {
		if _, _, err := ts.portfolioContribution(t.Context(), nil, in); err == nil {
			t.Errorf("%+v 應回錯誤", in)
		}
	}
	broken := &portfolioContributionToolset{cq: unreachable, logf: silentLog}
	if _, _, err := broken.portfolioContribution(t.Context(), nil, PortfolioContributionInput{}); err == nil || err.Error() != errInternal {
		t.Fatalf("內部錯誤不可外洩:%v", err)
	}
}

// TestPortfolioHistoryMoneyWeighted 驗證資金加權報酬段落:有年化、未滿一年、舊版 API 不列。
func TestPortfolioHistoryMoneyWeighted(t *testing.T) {
	h := sampleHistory()
	h.Dividends, h.MoneyWeightedReturnPercent, h.MoneyWeightedAnnualizedPercent = ptr(52000.0), ptr(80.12), ptr(80.5)
	assertContains(t, portfolioHistoryText(h, 12), "資金加權報酬(XIRR,含入帳股利 5.2 萬)80.12%(年化 80.5%);和時間加權報酬的差距來自加減碼時點與股利。")
	h.MoneyWeightedAnnualizedPercent = nil
	if got := portfolioHistoryText(h, 6); strings.Contains(got, "80.12%(年化") {
		t.Errorf("未滿一年不列年化:%s", got)
	}
	h.MoneyWeightedReturnPercent = nil
	if got := portfolioHistoryText(h, 6); strings.Contains(got, "XIRR") {
		t.Errorf("舊版 API 不列資金加權:%s", got)
	}
}

// TestTotalReturnNote 驗證指數摘要的報酬指數附註:有起點時列含息與不含息漲幅,缺值時省略。
func TestTotalReturnNote(t *testing.T) {
	points := []IndexPoint{
		{Date: "2026-12-11", Index: ptr(27000.0), TotalReturnIndex: ptr(60000.0)},
		{Date: "2026-11-11", Index: ptr(25000.0), TotalReturnIndex: ptr(55000.0)},
	}
	if got := totalReturnNote(points); got != ";報酬指數(含息) 60000;2026-11-11 起加權指數 8%、含息 9.09%" {
		t.Fatalf("附註錯誤:%q", got)
	}
	if got := totalReturnNote(points[:1]); got != ";報酬指數(含息) 60000" {
		t.Fatalf("單筆附註錯誤:%q", got)
	}
	points[1].TotalReturnIndex = nil
	if got := totalReturnNote(points); got != ";報酬指數(含息) 60000" {
		t.Fatalf("起點缺報酬指數時只列最新值:%q", got)
	}
	points[0].TotalReturnIndex = nil
	if got := totalReturnNote(points); got != "" {
		t.Fatalf("沒有報酬指數時不列:%q", got)
	}
}

// TestRound52ToolsRegistered 經由 tools/list 確認新工具有註冊且有權限政策。
func TestRound52ToolsRegistered(t *testing.T) {
	names := registeredToolNames(t)
	if !slices.Contains(names, "get_portfolio_contribution") {
		t.Error("缺少工具 get_portfolio_contribution")
	}
	if policy, ok := PolicyOf("get_portfolio_contribution"); !ok || policy.Permission != PermPortfolioView || !policy.Personal {
		t.Errorf("get_portfolio_contribution 政策錯誤:%+v %v", policy, ok)
	}
}
