// Package stock 的 API client 實作讓 MCP 在不持有資料庫憑證的情況下，透過
// stock_rust 的版本化 Data API 取得唯讀資料;這是本服務唯一的資料來源。
package stock

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// maxAPIResponseBytes 是單一 Data API 回應允許解析的上限(32 MiB)。
	// 正常回應遠小於此值,這只是防止對端異常時無上限地吃記憶體。
	maxAPIResponseBytes = 32 << 20
	// maxDrainBytes 是關閉連線前願意丟棄讀取的 body 上限(64 KiB),用來
	// 換取底層 TCP 連線可以被重複使用。
	maxDrainBytes = 64 << 10
)

// APIClient 是 stock_rust Data API 的 HTTP 實作；不記錄 API key，並以明確 timeout 避免內網故障時卡住 MCP worker。
type APIClient struct {
	baseURL, apiKey string
	// personalKey 是持股類端點（/api/v1/portfolio/*）專用的 DATA_API_PERSONAL_KEY（會員系統計畫 5.0.1）；
	// 未設定時沿用 apiKey（stock_rust 的 DATA_API_STRICT_SCOPE=false 相容期）。
	personalKey string
	// leases 請領重運算租約（4-04）；nil 時回測請求不帶租約（相容期）。
	leases LeaseIssuer
	client *http.Client
	// busyWaits 是回測伺服器忙碌時每次重試前的等待,測試可清空。
	busyWaits []time.Duration
}

// WithLeases 設定重運算租約的請領 client，回傳同一個 client 方便串接。
func (c *APIClient) WithLeases(leases LeaseIssuer) *APIClient {
	c.leases = leases
	return c
}

// WithPersonalKey 設定持股類端點使用的金鑰，回傳同一個 client 方便串接。
func (c *APIClient) WithPersonalKey(key string) *APIClient {
	c.personalKey = key
	return c
}

// isPersonalPath 判斷是否為持股類端點。
func isPersonalPath(path string) bool { return strings.HasPrefix(path, "/api/v1/portfolio/") }

// keyFor 依端點類別選金鑰。
func (c *APIClient) keyFor(path string) string {
	if isPersonalPath(path) && c.personalKey != "" {
		return c.personalKey
	}
	return c.apiKey
}

// scopedPath 在持股類 GET 補上 context 中的 household_id（工具包裝層經 resolveMemberID 放入）。
func scopedPath(ctx context.Context, path string) string {
	scope, ok := dataScopeFrom(ctx)
	if !ok || !isPersonalPath(path) {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "household_id=" + strconv.FormatInt(scope.HouseholdID, 10)
}

// scopedBody 在持股類寫入的 JSON body 補上 household_id、actor_source=mcp 與 actor_ref（Token id）。
func scopedBody(ctx context.Context, path string, body []byte) ([]byte, error) {
	scope, ok := dataScopeFrom(ctx)
	if !ok || !isPersonalPath(path) {
		return body, nil
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, fmt.Errorf("補上家庭欄位:%w", err)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	fields["household_id"] = scope.HouseholdID
	fields["actor_source"] = "mcp"
	fields["actor_ref"] = scope.ActorRef
	return json.Marshal(fields)
}

// NewAPIClient 建立 Data API client；baseURL 必須是可到達的內網服務根位址。
func NewAPIClient(baseURL, apiKey string, timeout time.Duration) *APIClient {
	return &APIClient{baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, client: &http.Client{Timeout: timeout}, busyWaits: backtestBusyWaits}
}

// SearchStock 查詢符合關鍵字的股票清單。
func (c *APIClient) SearchStock(ctx context.Context, query string, limit int) ([]Stock, error) {
	var body struct {
		Stocks []Stock `json:"stocks"`
	}
	if err := c.get(ctx, "/api/v1/stocks/search?query="+url.QueryEscape(query)+fmt.Sprintf("&limit=%d", limit), &body); err != nil {
		return nil, err
	}
	return body.Stocks, nil
}

// LatestDailyQuote 查詢股票與可選最新日報價；404 代表股票不存在。
func (c *APIClient) LatestDailyQuote(ctx context.Context, symbol string) (*LatestDailyQuote, error) {
	var body LatestDailyQuote
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/latest-quote", &body)
	if err != nil || !found {
		return nil, err
	}
	return &body, nil
}

// PriceHistory 查詢歷史日線；404 轉為 ErrStockNotFound 以維持 db/api 模式語意一致。
// adjusted 為 true 時要求 Data API 附上還原權值價格。
func (c *APIClient) PriceHistory(ctx context.Context, symbol string, from, to *time.Time, limit int, adjusted bool) ([]HistoricalQuote, error) {
	values := url.Values{"limit": []string{fmt.Sprint(limit)}}
	if adjusted {
		values.Set("adjusted", "true")
	}
	if from != nil {
		values.Set("from", from.Format("2006-01-02"))
	}
	if to != nil {
		values.Set("to", to.Format("2006-01-02"))
	}
	var body struct {
		Quotes []HistoricalQuote `json:"quotes"`
	}
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/price-history?"+values.Encode(), &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrStockNotFound
	}
	return body.Quotes, nil
}

// StockProfile 查詢完整股票 profile；404 代表股票不存在。
func (c *APIClient) StockProfile(ctx context.Context, symbol string) (*Profile, error) {
	var body Profile
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/profile", &body)
	if err != nil || !found {
		return nil, err
	}
	return &body, nil
}

// RealtimeSnapshot 查詢近即時快照；404 會保留為 nil，讓工具可顯示 API 區分過的安全訊息。
func (c *APIClient) RealtimeSnapshot(ctx context.Context, symbol string) (*RealtimeSnapshot, error) {
	var body RealtimeSnapshot
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/realtime-snapshot", &body)
	if err != nil || !found {
		return nil, err
	}
	return &body, nil
}

// MonthlyRevenueHistory 查詢月營收歷史;404 轉為 ErrStockNotFound。
//
// 回傳完整 envelope(而非只有內層清單),讓 data_as_of 維持「由
// stock_rust 伺服器端單一來源決定」的原則,MCP 端不自行重算。
func (c *APIClient) MonthlyRevenueHistory(ctx context.Context, symbol string, opt RevenueHistoryOptions) (*MonthlyRevenueHistory, error) {
	values := url.Values{"limit": []string{fmt.Sprint(opt.Limit)}}
	if opt.From != "" {
		values.Set("from", opt.From)
	}
	if opt.To != "" {
		values.Set("to", opt.To)
	}
	var body MonthlyRevenueHistory
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/monthly-revenues?"+values.Encode(), &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrStockNotFound
	}
	// 防禦性保證:即使伺服器端序列化出 null,對外也永遠是空陣列——
	// 「查無資料」在 JSON 輸出必須是 [] 而非 null(計畫 §3.4)。
	if body.Revenues == nil {
		body.Revenues = []MonthlyRevenue{}
	}
	return &body, nil
}

// FinancialStatementHistory 查詢季/年度財報歷史;404 轉為 ErrStockNotFound。
func (c *APIClient) FinancialStatementHistory(ctx context.Context, symbol string, opt StatementHistoryOptions) (*FinancialStatementHistory, error) {
	values := url.Values{"limit": []string{fmt.Sprint(opt.Limit)}}
	if opt.PeriodType != "" {
		values.Set("period_type", opt.PeriodType)
	}
	var body FinancialStatementHistory
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/financial-statements?"+values.Encode(), &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrStockNotFound
	}
	if body.Statements == nil {
		body.Statements = []FinancialStatement{}
	}
	return &body, nil
}

// DividendHistory 查詢股利發放歷史;404 轉為 ErrStockNotFound。
func (c *APIClient) DividendHistory(ctx context.Context, symbol string, opt DividendHistoryOptions) (*DividendHistory, error) {
	values := url.Values{"limit": []string{fmt.Sprint(opt.Limit)}}
	// FromYear/ToYear 的 0 值代表「未提供」,不放進 query string,讓
	// 伺服器端自行套用「不限制年度」的預設語意。
	if opt.FromYear != 0 {
		values.Set("from_year", fmt.Sprint(opt.FromYear))
	}
	if opt.ToYear != 0 {
		values.Set("to_year", fmt.Sprint(opt.ToYear))
	}
	var body DividendHistory
	found, err := c.getFound(ctx, "/api/v1/stocks/"+url.PathEscape(symbol)+"/dividends?"+values.Encode(), &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrStockNotFound
	}
	if body.Dividends == nil {
		body.Dividends = []Dividend{}
	}
	return &body, nil
}

// StockValuation 查詢個股估值並回傳完整 envelope；404 只代表股票不存在。
// 股票存在但 31 天回溯窗口內沒有估值時，Data API 會以 200 回傳
// valuation:null，client 會原樣保留而不把它誤判成錯誤。
func (c *APIClient) StockValuation(ctx context.Context, symbol string, opt ValuationOptions) (*ValuationEnvelope, error) {
	values := url.Values{}
	if opt.Date != "" {
		values.Set("date", opt.Date)
	}
	path := "/api/v1/stocks/" + url.PathEscape(symbol) + "/valuation"
	if query := values.Encode(); query != "" {
		path += "?" + query
	}
	var body ValuationEnvelope
	found, err := c.getFound(ctx, path, &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrStockNotFound
	}
	return &body, nil
}

// MarketBreadth 查詢市場廣度序列並保留伺服器端決定的 data_as_of。
func (c *APIClient) MarketBreadth(ctx context.Context, opt MarketBreadthOptions) (*MarketBreadth, error) {
	values := url.Values{
		"market": []string{opt.Market},
		"days":   []string{fmt.Sprint(opt.Days)},
	}
	if opt.Date != "" {
		values.Set("date", opt.Date)
	}
	var body MarketBreadth
	found, err := c.getFound(ctx, "/api/v1/market/breadth?"+values.Encode(), &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrMarketDataNotFound
	}
	if body.History == nil {
		body.History = []MarketBreadthPoint{}
	}
	return &body, nil
}

// DividendYieldRanking 查詢殖利率排行並回傳完整 envelope。
// market=all 的「上市加上櫃、不含興櫃」語意由 Data API 統一實作，
// client 只傳固定 enum，避免兩端各自維護市場 id 對映。
func (c *APIClient) DividendYieldRanking(ctx context.Context, opt YieldRankingOptions) (*DividendYieldRanking, error) {
	values := url.Values{
		"market": []string{opt.Market},
		"limit":  []string{fmt.Sprint(opt.Limit)},
	}
	if opt.Date != "" {
		values.Set("date", opt.Date)
	}
	if opt.IndustryID != 0 {
		values.Set("industry_id", fmt.Sprint(opt.IndustryID))
	}
	var body DividendYieldRanking
	found, err := c.getFound(ctx, "/api/v1/market/dividend-yield-ranking?"+values.Encode(), &body)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrMarketDataNotFound
	}
	if body.Stocks == nil {
		body.Stocks = []YieldRank{}
	}
	return &body, nil
}

// ScreenStocks 以固定白名單 query parameters 查詢條件選股，並回傳完整
// envelope。浮點門檻只有非 nil 時才送出，因為 0 是合法條件，不能用
// Go 零值把「未提供」與「門檻為 0」混為一談。
func (c *APIClient) ScreenStocks(ctx context.Context, opt ScreenOptions) (*Screening, error) {
	values := url.Values{
		"market":     []string{opt.Market},
		"sort_by":    []string{opt.SortBy},
		"sort_order": []string{opt.SortOrder},
		"limit":      []string{fmt.Sprint(opt.Limit)},
	}
	if opt.IndustryID != 0 {
		values.Set("industry_id", fmt.Sprint(opt.IndustryID))
	}
	if len(opt.ExcludeIndustryIDs) > 0 {
		ids := make([]string, len(opt.ExcludeIndustryIDs))
		for i, id := range opt.ExcludeIndustryIDs {
			ids[i] = fmt.Sprint(id)
		}
		values.Set("exclude_industry_ids", strings.Join(ids, ","))
	}
	if opt.ValuationBand != "" {
		values.Set("valuation_band", opt.ValuationBand)
	}
	if opt.MinRevenueYOYPercent != nil {
		values.Set("min_revenue_yoy_percent", formatFloat(*opt.MinRevenueYOYPercent))
	}
	if opt.MinRevenueYOYStreak != nil {
		values.Set("min_revenue_yoy_streak", fmt.Sprint(*opt.MinRevenueYOYStreak))
	}
	if opt.MinRevenueYOY3MPercent != nil {
		values.Set("min_revenue_yoy_3m_percent", formatFloat(*opt.MinRevenueYOY3MPercent))
	}
	if opt.MinMonthlyRevenue != nil {
		values.Set("min_monthly_revenue", formatFloat(*opt.MinMonthlyRevenue))
	}
	if opt.MinEPS != nil {
		values.Set("min_eps", formatFloat(*opt.MinEPS))
	}
	if opt.MinROEPercent != nil {
		values.Set("min_roe_percent", formatFloat(*opt.MinROEPercent))
	}
	if opt.MinDividendYieldPercent != nil {
		values.Set("min_dividend_yield_percent", formatFloat(*opt.MinDividendYieldPercent))
	}
	if opt.MinFScore != nil {
		values.Set("min_f_score", fmt.Sprint(*opt.MinFScore))
	}
	if opt.MinGrossMarginPercent != nil {
		values.Set("min_gross_margin_percent", formatFloat(*opt.MinGrossMarginPercent))
	}
	if opt.MaxDebtRatioPercent != nil {
		values.Set("max_debt_ratio_percent", formatFloat(*opt.MaxDebtRatioPercent))
	}
	if opt.PositiveFreeCashFlow {
		values.Set("positive_free_cash_flow", "true")
	}
	if opt.MinOperatingMarginPercent != nil {
		values.Set("min_operating_margin_percent", formatFloat(*opt.MinOperatingMarginPercent))
	}
	if opt.MarginsYoYUp {
		values.Set("margins_yoy_up", "true")
	}
	if opt.RevenueRecord {
		values.Set("revenue_record", "true")
	}
	if opt.MinRSScore != nil {
		values.Set("min_rs_score", fmt.Sprint(*opt.MinRSScore))
	}
	if opt.MinForeignStreak != nil {
		values.Set("min_foreign_streak", fmt.Sprint(*opt.MinForeignStreak))
	}
	if opt.MinTrustStreak != nil {
		values.Set("min_trust_streak", fmt.Sprint(*opt.MinTrustStreak))
	}
	if opt.MinAvgTradeValue != nil {
		values.Set("min_avg_trade_value", fmt.Sprint(*opt.MinAvgTradeValue))
	}
	if opt.MaxPE != nil {
		values.Set("max_pe", formatFloat(*opt.MaxPE))
	}
	if opt.MaxPB != nil {
		values.Set("max_pb", formatFloat(*opt.MaxPB))
	}
	if opt.MinMajorChange != nil {
		values.Set("min_major_change", formatFloat(*opt.MinMajorChange))
	}
	if opt.MajorChangeWeeks > 0 {
		values.Set("major_change_weeks", fmt.Sprint(opt.MajorChangeWeeks))
	}
	if opt.MinHolder400Change != nil {
		values.Set("min_holder_400_change", formatFloat(*opt.MinHolder400Change))
	}
	if opt.MaxMarginChangePercent != nil {
		values.Set("max_margin_change_percent", formatFloat(*opt.MaxMarginChangePercent))
	}
	if opt.MaxPEG != nil {
		values.Set("max_peg", formatFloat(*opt.MaxPEG))
	}
	if opt.MaxVolatilityPercent != nil {
		values.Set("max_volatility_percent", formatFloat(*opt.MaxVolatilityPercent))
	}
	if opt.MaxBeta != nil {
		values.Set("max_beta", formatFloat(*opt.MaxBeta))
	}
	if opt.MaxBias240 != nil {
		values.Set("max_bias240", formatFloat(*opt.MaxBias240))
	}
	if opt.MinMarketCap != nil {
		values.Set("min_market_cap", formatFloat(*opt.MinMarketCap))
	}
	if opt.MinProfitYears > 0 {
		values.Set("min_profit_years", fmt.Sprint(opt.MinProfitYears))
	}
	if opt.MaxPBPercentile != nil {
		values.Set("max_pb_percentile", formatFloat(*opt.MaxPBPercentile))
	}
	if opt.MinRDRatioPercent != nil {
		values.Set("min_rd_ratio_percent", formatFloat(*opt.MinRDRatioPercent))
	}
	if opt.MaxPEPBProduct != nil {
		values.Set("max_pe_pb_product", formatFloat(*opt.MaxPEPBProduct))
	}
	if opt.MinCurrentRatio != nil {
		values.Set("min_current_ratio", formatFloat(*opt.MinCurrentRatio))
	}
	if opt.MinAnnualROEPercent != nil {
		values.Set("min_annual_roe_percent", formatFloat(*opt.MinAnnualROEPercent))
	}
	if opt.MinROEYears > 0 {
		values.Set("min_roe_years", fmt.Sprint(opt.MinROEYears))
	}
	if opt.MaxPSR != nil {
		values.Set("max_psr", formatFloat(*opt.MaxPSR))
	}
	if opt.MinAvgNetMargin3Y != nil {
		values.Set("min_avg_net_margin_3y", formatFloat(*opt.MinAvgNetMargin3Y))
	}
	if opt.RangeBreakoutDays > 0 {
		values.Set("range_breakout_days", fmt.Sprint(opt.RangeBreakoutDays))
	}
	if opt.MinEPSYoYPercent != nil {
		values.Set("min_eps_yoy_percent", formatFloat(*opt.MinEPSYoYPercent))
	}
	if opt.MinAnnualEPSGrowthPercent != nil {
		values.Set("min_annual_eps_growth_percent", formatFloat(*opt.MinAnnualEPSGrowthPercent))
	}
	if opt.NewHighDays > 0 {
		values.Set("new_high_days", fmt.Sprint(opt.NewHighDays))
	}
	if opt.MinFillRatePercent != nil {
		values.Set("min_fill_rate_percent", formatFloat(*opt.MinFillRatePercent))
	}
	if opt.MaxAvgFillDays != nil {
		values.Set("max_avg_fill_days", formatFloat(*opt.MaxAvgFillDays))
	}
	if opt.MinDividendYears > 0 {
		values.Set("min_dividend_years", fmt.Sprint(opt.MinDividendYears))
	}
	if opt.MinDividendGrowthYears > 0 {
		values.Set("min_dividend_growth_years", fmt.Sprint(opt.MinDividendGrowthYears))
	}
	if opt.TrendTemplate {
		values.Set("trend_template", "true")
	}
	if opt.MinRevenueAccelerationMonths > 0 {
		values.Set("min_revenue_acceleration_months", fmt.Sprint(opt.MinRevenueAccelerationMonths))
	}

	var body Screening
	if err := c.get(ctx, "/api/v1/stocks/screen?"+values.Encode(), &body); err != nil {
		return nil, err
	}
	if body.Stocks == nil {
		body.Stocks = []ScreenedStock{}
	}
	return &body, nil
}

// MarketIndexHistory 查詢台股大盤 TAIEX 指數歷史並回傳完整 envelope。
//
// 這是市場層級 endpoint,契約上沒有 404 語意(查無資料回 200 空陣列),
// 因此使用 c.get:404 反而代表路由不存在等部署異常,必須是一般 error,
// 交由 tool 層記 log 並回安全通用訊息。
func (c *APIClient) MarketIndexHistory(ctx context.Context, opt IndexHistoryOptions) (*MarketIndexHistory, error) {
	values := url.Values{"limit": []string{fmt.Sprint(opt.Limit)}}
	// From/To 空字串代表「未提供」,不放進 query string,讓伺服器端套用
	// 「不限制區間」的預設語意。
	if opt.From != "" {
		values.Set("from", opt.From)
	}
	if opt.To != "" {
		values.Set("to", opt.To)
	}
	var body MarketIndexHistory
	if err := c.get(ctx, "/api/v1/market/index-history?"+values.Encode(), &body); err != nil {
		return nil, err
	}
	// 防禦性保證:即使伺服器端序列化出 null,對外也永遠是空陣列——
	// 「查無資料」在 JSON 輸出必須是 [] 而非 null(計畫 §3.4)。
	if body.Points == nil {
		body.Points = []IndexPoint{}
	}
	return &body, nil
}

// DividendCalendar 查詢日期區間內的除權息與股利發放行事曆,回傳完整
// envelope。同為市場層級 endpoint,404 即異常,使用 c.get。
func (c *APIClient) DividendCalendar(ctx context.Context, opt CalendarOptions) (*DividendCalendar, error) {
	// EventType 由 tool 層保證已套用預設值 "all",固定送出;From/To 空
	// 字串代表未提供,交由伺服器端套用「查詢當日起 30 天」的預設區間。
	values := url.Values{
		"event_type": []string{opt.EventType},
		"limit":      []string{fmt.Sprint(opt.Limit)},
	}
	if opt.From != "" {
		values.Set("from", opt.From)
	}
	if opt.To != "" {
		values.Set("to", opt.To)
	}
	var body DividendCalendar
	if err := c.get(ctx, "/api/v1/market/dividend-calendar?"+values.Encode(), &body); err != nil {
		return nil, err
	}
	if body.Events == nil {
		body.Events = []DividendEvent{}
	}
	return &body, nil
}

// QfiiHoldingRanking 查詢外資(QFII)持股排行,回傳完整 envelope。
//
// 這是 stocks 表最近一次每日更新的「當前快照」,沒有歷史序列;契約
// (§4.10)因此規定 data_as_of 固定為 null,client 原樣保留,由 tool 層
// 以文字說明快照語意。市場層級 endpoint,404 即異常,使用 c.get。
func (c *APIClient) QfiiHoldingRanking(ctx context.Context, opt QfiiRankingOptions) (*QfiiHoldingRanking, error) {
	// Market/SortBy 由 tool 層保證已套用預設值,固定送出;IndustryID 的
	// 0 值代表未提供,不放進 query string(產業代碼從 1 起算,0 不是
	// 合法代碼,不會與真實條件混淆)。
	values := url.Values{
		"market":  []string{opt.Market},
		"sort_by": []string{opt.SortBy},
		"limit":   []string{fmt.Sprint(opt.Limit)},
	}
	if opt.IndustryID != 0 {
		values.Set("industry_id", fmt.Sprint(opt.IndustryID))
	}
	var body QfiiHoldingRanking
	if err := c.get(ctx, "/api/v1/market/qfii-holding-ranking?"+values.Encode(), &body); err != nil {
		return nil, err
	}
	if body.Stocks == nil {
		body.Stocks = []QfiiHolding{}
	}
	return &body, nil
}

// MarketMovers 查詢當日漲跌幅／成交量排行,回傳完整 envelope。
//
// 資料來源(盤中即時 / 收盤日線)由 stock_rust 依即時快取狀態決定,
// client 不傳任何來源參數,也不改寫伺服器回報的 source / is_realtime /
// data_as_of——這三個欄位是呼叫端判斷「手上這份資料是什麼」的唯一依據,
// 任何一端擅自推斷都會造成前一交易日資料被當成今日行情。
//
// 市場層級 endpoint 沒有個股 404 語意:合法條件查無資料時 Data API 回
// 200 空陣列,只有整張日線表都沒有資料(部署異常)才會 404,因此使用
// c.get 讓 404 直接成為錯誤。
func (c *APIClient) MarketMovers(ctx context.Context, opt MoversOptions) (*MarketMovers, error) {
	// RankBy/Market 由 tool 層保證已套用預設值,固定送出。
	values := url.Values{
		"rank_by": []string{opt.RankBy},
		"market":  []string{opt.Market},
		"limit":   []string{fmt.Sprint(opt.Limit)},
	}
	var body MarketMovers
	if err := c.get(ctx, "/api/v1/market/movers?"+values.Encode(), &body); err != nil {
		return nil, err
	}
	// 防禦性保證:「查無資料」在 JSON 輸出必須是 [] 而非 null(§3.4)。
	if body.Movers == nil {
		body.Movers = []Mover{}
	}
	return &body, nil
}

// get 執行成功必為 200 的 GET 請求。
func (c *APIClient) get(ctx context.Context, path string, output any) error {
	found, err := c.getFound(ctx, path, output)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("資料 API 回傳 404")
	}
	return nil
}

// getFound 將 404 交給呼叫端解讀，其餘非 2xx 狀態都維持安全的通用錯誤。
func (c *APIClient) getFound(ctx context.Context, path string, output any) (bool, error) {
	return c.getFoundWithHeaders(ctx, path, output, nil)
}

// getFoundWithHeaders 同 getFound，另外帶上額外標頭（回測租約）。
func (c *APIClient) getFoundWithHeaders(ctx context.Context, path string, output any, extra http.Header) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+scopedPath(ctx, path), nil)
	if err != nil {
		return false, fmt.Errorf("建立資料 API 請求:%w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.keyFor(path))
	for name, values := range extra {
		req.Header[name] = values
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("呼叫資料 API:%w", err)
	}
	defer func() {
		// 關閉之前先把還沒讀完的 body 丟棄。Go 的 http.Transport 只有在
		// response body 被「完整讀到 EOF」之後,才會把底層 TCP 連線放回
		// 連線池重複使用;直接 Close 一個沒讀完的 body 會讓連線被丟棄,
		// 下一次請求就得重新建立連線(TCP 三次握手 + 可能的 TLS 交握)。
		//
		// 這件事在 404 與非 2xx 這兩條路徑上特別重要:它們完全沒有讀取
		// body 就直接返回,而查無資料(404)在正常使用中相當常見,若不
		// drain,等於每一次查無資料都白白丟掉一條內網連線。
		//
		// 用 io.LimitReader 包一層當作保險:萬一對端回傳一個異常巨大的
		// 錯誤頁面,drain 的成本也有上限,不會為了重用連線反而卡住。
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, &apiStatusError{status: resp.StatusCode}
	}
	// 以 io.LimitReader 限制單一回應的最大解析量。Data API 是內網的受信任
	// 服務,正常回應(即使是 365 筆日線或 200 筆行事曆事件)也只有數百 KB,
	// 離上限還很遠;這一層防的是「對端故障或被取代成惡意服務」時,一份
	// 無上限的回應把 MCP server 的記憶體吃光——不信任任何外部輸入的大小,
	// 即使那個外部是自己人的服務。
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(output); err != nil {
		return false, fmt.Errorf("解析資料 API 回應:%w", err)
	}
	return true, nil
}

// put 執行帶有 JSON request body 的 PUT 請求。
func (c *APIClient) put(ctx context.Context, path string, input any, output any) error {
	return c.sendJSON(ctx, http.MethodPut, path, input, output)
}

// post 執行帶有 JSON request body 的 POST 請求。
func (c *APIClient) post(ctx context.Context, path string, input any, output any) error {
	return c.sendJSON(ctx, http.MethodPost, path, input, output)
}

// sendJSON 送出帶 JSON body 的請求;非 200(含 404)一律回 [apiStatusError],由工具層解讀。
func (c *APIClient) sendJSON(ctx context.Context, method, path string, input any, output any) error {
	bodyBytes, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("序列化資料 API 請求:%w", err)
	}
	if bodyBytes, err = scopedBody(ctx, path, bodyBytes); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("建立資料 API 請求:%w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.keyFor(path))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("呼叫資料 API:%w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return &apiStatusError{status: resp.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(output); err != nil {
		return fmt.Errorf("解析資料 API 回應:%w", err)
	}
	return nil
}

// apiStatusError 是 Data API 回傳的非成功狀態(404 以外);保留狀態碼讓工具層區分
// 參數錯誤(422)與伺服器故障。
type apiStatusError struct {
	status int
}

func (e *apiStatusError) Error() string {
	return fmt.Sprintf("資料 API 回傳非成功狀態:%d", e.status)
}
