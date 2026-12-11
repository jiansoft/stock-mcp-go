// Package stock 測試第 51 輪新增的公開申購、持股相關係數、月份季節性、法人買超均價與多股比較工具。
package stock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// round51Server 模擬 Data API;queries 記錄每個路徑收到的 query string。
func round51Server(t *testing.T) (*APIClient, func(string) []string) {
	t.Helper()
	var mu sync.Mutex
	queries := map[string][]string{}
	bodies := map[string]string{
		"/api/v1/market/public-offerings":        `{"data_as_of":"2026-12-12","offerings":[{"stock_symbol":"7795","name":"長廣","market":"初上櫃","status":"open","status_label":"申購中","offering_price":56,"offering_price_final":false,"reference_price":80,"premium":24,"premium_percent":42.86,"expected_profit":24000,"subscription_shares":1000,"offering_start_date":"2026-12-10","offering_end_date":"2026-12-14","drawing_date":"2026-12-16","issue_date":"2026-12-22","lead_underwriter":"元大","qualified_applications":null,"winning_rate":1.5}]}`,
		"/api/v1/portfolio/correlation":          `{"member_id":0,"days":120,"from":"2026-06-01","to":"2026-12-11","observations":120,"volatility_percent":18.2,"weighted_volatility_percent":22.5,"diversification_ratio":1.24,"average_correlation":0.41,"holdings":[{"stock_symbol":"2330","name":"台積電","weight_percent":60,"volatility_percent":25,"average_correlation":0.5,"risk_contribution_percent":70}],"high_pairs":[{"first":"2330","second":"2454","correlation":0.72},{"first":"2454","second":"0056","correlation":0.3}],"low_pairs":[{"first":"2330","second":"0056","correlation":0.1}],"excluded":["6669"]}`,
		"/api/v1/market/seasonality":             `{"symbol":"TAIEX","name":"加權指數","years":10,"from":"2016-12","to":"2026-11","current_month":12,"basis":"price","months":[{"month":12,"years":10,"average_percent":2.1,"median_percent":1.8,"positive_rate":80,"best":{"year":2020,"percent":7.2},"worst":{"year":2018,"percent":-1.6}}]}`,
		"/api/v1/stocks/2330/institutional-cost": `{"stock_symbol":"2330","date":"2026-12-11","closing_price":1500,"items":[{"investor":"foreign","window":20,"days":20,"net_lots":-12000,"buy_days":8,"sell_days":12,"buy_lots":30000,"buy_price":1450.5,"sell_lots":42000,"sell_price":1480,"close_vs_buy_percent":3.41}]}`,
		"/api/v1/stocks/2454/institutional-cost": `{"stock_symbol":"2454","date":null,"closing_price":null,"items":null}`,
		"/api/v1/stocks/2330/profile":            `{"stock":{"stock_symbol":"2330","name":"台積電"},"quote":{"date":"2026-12-11","closing_price":1500,"change_range":1.2},"last_four_eps":60,"net_asset_value_per_share":200,"return_on_equity":30}`,
		"/api/v1/stocks/2454/profile":            `{"stock":{"stock_symbol":"2454","name":"聯發科"},"quote":null,"last_four_eps":null}`,
		"/api/v1/stocks/3008/profile":            `{"stock":{"stock_symbol":"3008","name":"大立光"},"quote":{"date":"2026-12-11","closing_price":2000},"last_four_eps":-1}`,
		"/api/v1/stocks/2330/valuation":          `{"stock_symbol":"2330","data_as_of":"2026-12-11","valuation":{"stock_symbol":"2330","date":"2026-12-11","percentage":55.5,"valuation_band":"合理"}}`,
		"/api/v1/stocks/3008/valuation":          `{"stock_symbol":"3008","data_as_of":null,"valuation":null}`,
		"/api/v1/market/cagr-ranking/2330":       `{"stock_symbol":"2330","metric":"total","date":"2026-12-11","principal":100000,"items":[{"period":"Y1","cagr_pct":"35.123","dividend_events":4,"data_complete":true,"has_anomaly":false,"survivorship_note":false},{"period":"Y3","cagr_pct":"bad","dividend_events":12,"data_complete":true,"has_anomaly":false,"survivorship_note":false},{"period":"M3","cagr_pct":"5","dividend_events":1,"data_complete":true,"has_anomaly":false,"survivorship_note":false}]}`,
	}
	failing := map[string]int{
		"/api/v1/stocks/2454/valuation":    http.StatusInternalServerError,
		"/api/v1/market/cagr-ranking/2454": http.StatusNotFound,
		"/api/v1/market/cagr-ranking/3008": http.StatusInternalServerError,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries[r.URL.Path] = append(queries[r.URL.Path], r.URL.RawQuery)
		mu.Unlock()
		if status, ok := failing[r.URL.Path]; ok {
			w.WriteHeader(status)
			return
		}
		body, ok := bodies[r.URL.Path]
		if !ok || r.URL.Query().Get("symbol") == "9999" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == "/api/v1/portfolio/correlation" && r.URL.Query().Get("days") == "40" {
			body = `{"member_id":3,"days":40,"observations":0,"holdings":[],"high_pairs":[],"low_pairs":[],"excluded":[]}`
		}
		if r.URL.Path == "/api/v1/market/public-offerings" && r.URL.Query().Get("recent_days") == "0" {
			body = `{"data_as_of":"2026-12-12","offerings":null}`
		}
		if r.URL.Path == "/api/v1/market/seasonality" && r.URL.Query().Get("symbol") == "2330" {
			body = `{"symbol":"2330","name":"台積電","years":3,"from":null,"to":null,"current_month":12,"basis":"total","months":null}`
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewAPIClient(server.URL, "secret", time.Second), func(path string) []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(queries[path])
	}
}

// assertContains 確認摘要含有全部片段。
func assertContains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("摘要缺少 %q:%s", want, text)
		}
	}
}

var (
	silentLog   = func(string, ...any) {}
	unreachable = NewAPIClient("http://127.0.0.1:1", "secret", time.Second)
)

func TestPublicOfferingsTool(t *testing.T) {
	client, queries := round51Server(t)
	ts := &publicOfferingsToolset{pq: client, logf: silentLog}
	result, output, err := ts.publicOfferings(t.Context(), nil, PublicOfferingsInput{})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "共 1 筆", "7795 長廣(初上櫃)申購中", "承銷價 56(暫定)", "中籤率 1.5%")
	if out := output.(PublicOfferingsOutput); out.DataKind != "public_offerings" || len(out.Offerings) != 1 {
		t.Fatalf("structured output 錯誤:%#v", out)
	}
	zero := 0
	result, _, err = ts.publicOfferings(t.Context(), nil, PublicOfferingsInput{RecentDays: &zero})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "沒有申購中")
	if got := queries("/api/v1/market/public-offerings"); !slices.Equal(got, []string{"", "recent_days=0"}) {
		t.Fatalf("query string 錯誤:%q", got)
	}
	for _, days := range []int{-1, 91} {
		if _, _, err := ts.publicOfferings(t.Context(), nil, PublicOfferingsInput{RecentDays: &days}); err == nil {
			t.Errorf("recent_days=%d 應回錯誤", days)
		}
	}
	broken := &publicOfferingsToolset{pq: unreachable, logf: silentLog}
	if _, _, err := broken.publicOfferings(t.Context(), nil, PublicOfferingsInput{}); err == nil || err.Error() != errInternal {
		t.Fatalf("內部錯誤不可外洩:%v", err)
	}
}

func TestPortfolioCorrelationTool(t *testing.T) {
	client, queries := round51Server(t)
	ts := &portfolioCorrelationToolset{cq: client, logf: silentLog}
	result, output, err := ts.portfolioCorrelation(t.Context(), nil, PortfolioCorrelationInput{})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "組合年化波動 18.2%", "分散比率 1.24", "2330 台積電 權重 60%", "風險貢獻 70%",
		"相關最高:2330/2454 0.72、2454/0056 0.3", "相關最低:2330/0056 0.1", "資料不足未納入:[6669]")
	if out := output.(PortfolioCorrelationOutput); out.DataKind != "portfolio_correlation" {
		t.Fatalf("structured output 錯誤:%#v", out)
	}
	result, _, err = ts.portfolioCorrelation(t.Context(), nil, PortfolioCorrelationInput{Days: 40, MemberID: 3})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "無法計算相關係數(要求 40 個交易日)")
	if got := queries("/api/v1/portfolio/correlation"); !slices.Equal(got, []string{"", "days=40&member_id=3"}) {
		t.Fatalf("query string 錯誤:%q", got)
	}
	for _, in := range []PortfolioCorrelationInput{{Days: 39}, {Days: 501}, {MemberID: -1}} {
		if _, _, err := ts.portfolioCorrelation(t.Context(), nil, in); err == nil {
			t.Errorf("%+v 應回錯誤", in)
		}
	}
	bare := portfolioCorrelationSummary(&PortfolioCorrelationEnvelope{VolatilityPercent: ptr(10.0)})
	if strings.Contains(bare, "相關最高") || strings.Contains(bare, "未納入") {
		t.Fatalf("沒有組合與排除時不應列出:%s", bare)
	}
	broken := &portfolioCorrelationToolset{cq: unreachable, logf: silentLog}
	if _, _, err := broken.portfolioCorrelation(t.Context(), nil, PortfolioCorrelationInput{}); err == nil || err.Error() != errInternal {
		t.Fatalf("內部錯誤不可外洩:%v", err)
	}
}

func TestSeasonalityTool(t *testing.T) {
	client, queries := round51Server(t)
	ts := &seasonalityToolset{sq: client, logf: silentLog}
	result, output, err := ts.seasonality(t.Context(), nil, SeasonalityInput{Symbol: "taiex"})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "TAIEX 加權指數 月份季節性(2016-12～2026-11,不含息)",
		"12 月(本月):10 年平均 2.1%、中位數 1.8%、上漲機率 80%;最好 2020 年 7.2%、最差 2018 年 -1.6%")
	if out := output.(SeasonalityOutput); out.DataKind != "seasonality" {
		t.Fatalf("structured output 錯誤:%#v", out)
	}
	result, _, err = ts.seasonality(t.Context(), nil, SeasonalityInput{Symbol: "2330", Years: 3})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "2330 台積電 最近 3 年沒有完整月份資料")
	if got := queries("/api/v1/market/seasonality"); !slices.Equal(got, []string{"", "symbol=2330&years=3"}) {
		t.Fatalf("query string 錯誤:%q", got)
	}
	if _, _, err := ts.seasonality(t.Context(), nil, SeasonalityInput{Symbol: "9999"}); err == nil || !strings.Contains(err.Error(), "查無股票 9999") {
		t.Fatalf("404 應回查無股票:%v", err)
	}
	for _, in := range []SeasonalityInput{{Years: 31}, {Years: -1}, {Symbol: strings.Repeat("A", 25)}} {
		if _, _, err := ts.seasonality(t.Context(), nil, in); err == nil {
			t.Errorf("%+v 應回錯誤", in)
		}
	}
	broken := &seasonalityToolset{sq: unreachable, logf: silentLog}
	if _, _, err := broken.seasonality(t.Context(), nil, SeasonalityInput{}); err == nil || err.Error() != errInternal {
		t.Fatalf("內部錯誤不可外洩:%v", err)
	}
}

func TestInstitutionalCostTool(t *testing.T) {
	client, _ := round51Server(t)
	ts := &institutionalCostToolset{iq: client, logf: silentLog}
	result, output, err := ts.institutionalCost(t.Context(), nil, SymbolInput{Symbol: "2330"})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result), "2330 法人買超均價(截至 2026-12-11,收盤 1500",
		"外資 近 20 日(實有 20 日):淨 -12000 張;買超 8 日 30000 張、均價 1450.5(收盤相對 3.41%);賣超 12 日 42000 張、均價 1480")
	if out := output.(InstitutionalCostOutput); out.DataKind != "institutional_cost" {
		t.Fatalf("structured output 錯誤:%#v", out)
	}
	result, output, err = ts.institutionalCost(t.Context(), nil, SymbolInput{Symbol: "2454"})
	if err != nil || output.(InstitutionalCostOutput).Items == nil {
		t.Fatalf("沒有資料時 items 應為空陣列:%v", err)
	}
	assertContains(t, summaryOf(t, result), "2454 沒有法人籌碼資料")
	if _, _, err := ts.institutionalCost(t.Context(), nil, SymbolInput{Symbol: "9999"}); err == nil || !strings.Contains(err.Error(), "查無股票 9999") {
		t.Fatalf("404 應回查無股票:%v", err)
	}
	if _, _, err := ts.institutionalCost(t.Context(), nil, SymbolInput{}); err == nil {
		t.Fatal("空代號應回錯誤")
	}
	broken := &institutionalCostToolset{iq: unreachable, logf: silentLog}
	if _, _, err := broken.institutionalCost(t.Context(), nil, SymbolInput{Symbol: "2330"}); err == nil || err.Error() != errInternal {
		t.Fatalf("內部錯誤不可外洩:%v", err)
	}
}

func TestCompareStocksTool(t *testing.T) {
	client, _ := round51Server(t)
	ts := &compareStocksToolset{cq: client, logf: silentLog}
	result, output, err := ts.compareStocks(t.Context(), nil, CompareStocksInput{Symbols: []string{"2330", "2454", "3008"}})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, summaryOf(t, result),
		"2330 台積電:收盤 1500(2026-12-11,1.2%)、本益比 25、股價淨值比 7.5、ROE 30%、估值 合理(55.5%)、Y1 35.12%、Y3 無、Y5 無",
		"2454 聯發科:收盤 無(無,無)、本益比 無", "(估值區間目前無法取得)", "3008 大立光:收盤 2000", "(年化報酬目前無法取得)")
	stocks := output.(*StockComparison).Stocks
	if len(stocks) != 3 || stocks[0].StockSymbol != "2330" || stocks[2].PriceEarningsRatio != nil {
		t.Fatalf("structured output 錯誤:%#v", stocks)
	}
	for _, symbols := range [][]string{{"2330"}, {"1", "2", "3", "4", "5", "6"}, {"2330", "2330"}, {"2330", strings.Repeat("A", 25)}} {
		if _, _, err := ts.compareStocks(t.Context(), nil, CompareStocksInput{Symbols: symbols}); err == nil {
			t.Errorf("%v 應回錯誤", symbols)
		}
	}
	if _, _, err := ts.compareStocks(t.Context(), nil, CompareStocksInput{Symbols: []string{"2330", "9999"}}); err == nil || err.Error() != "查無股票 9999" {
		t.Fatalf("不存在的股票應指名:%v", err)
	}
	broken := &compareStocksToolset{cq: unreachable, logf: silentLog}
	if _, _, err := broken.compareStocks(t.Context(), nil, CompareStocksInput{Symbols: []string{"2330", "2454"}}); err == nil || err.Error() != errInternal {
		t.Fatalf("內部錯誤不可外洩:%v", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := ts.compareStocks(cancelled, nil, CompareStocksInput{Symbols: []string{"2330", "2454"}}); err == nil || !strings.Contains(err.Error(), "逾時或已取消") {
		t.Fatalf("取消應回逾時訊息:%v", err)
	}
}

// TestRound51ToolsRegistered 經由 tools/list 確認五個工具都有註冊且為唯讀。
func TestRound51ToolsRegistered(t *testing.T) {
	names := registeredToolNames(t)
	for _, want := range []string{"get_public_offerings", "get_portfolio_correlation", "get_market_seasonality", "get_institutional_cost", "compare_stocks"} {
		if !slices.Contains(names, want) {
			t.Errorf("缺少工具 %s", want)
		}
		if _, ok := PolicyOf(want); !ok {
			t.Errorf("%s 缺工具政策", want)
		}
	}
}
