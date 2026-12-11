// Package stock 的 compare_stocks 工具:2～5 檔股票並排比較報價、本益比、股價淨值比、ROE、
// 估值區間與含息年化報酬。
//
// 由既有的 profile、valuation 與 CAGR 三個 Data API 組成,每檔三個請求、各檔並行;
// 單一區塊失敗只在該檔列警示,不影響其他股票。
package stock

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// compareCagrPeriods 是比較表列出的含息年化報酬期間。
var compareCagrPeriods = []string{"Y1", "Y3", "Y5", "Y10"}

// ComparedStock 是一檔股票的比較欄位;沒有資料的欄位為 nil。
type ComparedStock struct {
	StockSymbol           string             `json:"stock_symbol"`
	Name                  string             `json:"name"`
	Date                  *string            `json:"date"`
	ClosingPrice          *float64           `json:"closing_price"`
	ChangeRange           *float64           `json:"change_range"`
	LastFourEPS           *float64           `json:"last_four_eps"`
	PriceEarningsRatio    *float64           `json:"price_earnings_ratio"`
	NetAssetValuePerShare *float64           `json:"net_asset_value_per_share"`
	PriceBookRatio        *float64           `json:"price_book_ratio"`
	ReturnOnEquity        *float64           `json:"return_on_equity"`
	ValuationBand         *string            `json:"valuation_band"`
	ValuationPercentage   *float64           `json:"valuation_percentage"`
	CagrPercent           map[string]*string `json:"cagr_percent"`
	Warnings              []string           `json:"warnings,omitempty"`
}

// StockComparison 是 compare_stocks 的結構化結果,順序與輸入相同。
type StockComparison struct {
	DataKind   string          `json:"data_kind"`
	IsRealtime bool            `json:"is_realtime"`
	Disclaimer string          `json:"disclaimer"`
	Stocks     []ComparedStock `json:"stocks"`
}

// CompareQuerier 是 compare_stocks 對資料來源的需求介面;只有 *APIClient 實作。
type CompareQuerier interface {
	CompareStocks(ctx context.Context, symbols []string) (*StockComparison, error)
}

// CompareStocks 並行查詢每檔的基本資料、估值與 CAGR;任一檔不存在回 ErrStockNotFound(訊息帶代號)。
func (c *APIClient) CompareStocks(ctx context.Context, symbols []string) (*StockComparison, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	stocks := make([]ComparedStock, len(symbols))
	errs := make([]error, len(symbols))
	// 最多 5 檔,每檔一個 goroutine 依序送 3 個請求,同時最多 5 個請求。
	var wg sync.WaitGroup
	for i, symbol := range symbols {
		wg.Go(func() { stocks[i], errs[i] = c.compareOne(ctx, symbol) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("%s: %w", symbols[i], err)
		}
	}
	return &StockComparison{DataKind: "stock_comparison", Disclaimer: AnalysisDisclaimer, Stocks: stocks}, nil
}

// compareOne 查詢單一股票;基本資料查不到回 ErrStockNotFound,估值與 CAGR 失敗只列警示。
func (c *APIClient) compareOne(ctx context.Context, symbol string) (ComparedStock, error) {
	profile, err := c.StockProfile(ctx, symbol)
	if err != nil {
		return ComparedStock{}, err
	}
	if profile == nil {
		return ComparedStock{}, ErrStockNotFound
	}
	out := ComparedStock{
		StockSymbol: symbol, Name: profile.Stock.Name, LastFourEPS: profile.LastFourEPS,
		NetAssetValuePerShare: profile.NetAssetValuePerShare, ReturnOnEquity: profile.ReturnOnEquity,
		CagrPercent: map[string]*string{},
	}
	if q := profile.Quote; q != nil {
		out.Date, out.ClosingPrice, out.ChangeRange = &q.Date, q.ClosingPrice, q.ChangeRange
		out.PriceEarningsRatio = ratio(q.ClosingPrice, profile.LastFourEPS)
		out.PriceBookRatio = ratio(q.ClosingPrice, profile.NetAssetValuePerShare)
	}
	if valuation, err := c.StockValuation(ctx, symbol, ValuationOptions{}); err != nil {
		out.Warnings = append(out.Warnings, "估值區間目前無法取得")
	} else if v := valuation.Valuation; v != nil {
		out.ValuationBand, out.ValuationPercentage = &v.ValuationBand, v.Percentage
	}
	cagr, err := c.StockCagr(ctx, symbol, "total")
	switch {
	case errors.Is(err, ErrStockNotFound):
	case err != nil:
		out.Warnings = append(out.Warnings, "年化報酬目前無法取得")
	default:
		for _, item := range cagr.Items {
			for _, period := range compareCagrPeriods {
				if item.Period == period {
					out.CagrPercent[period] = item.CagrPct
				}
			}
		}
	}
	return out, nil
}

// ratio 回傳 a ÷ b,兩者皆為正數才計算,四捨五入到小數兩位。
func ratio(a, b *float64) *float64 {
	if a == nil || b == nil || *a <= 0 || *b <= 0 {
		return nil
	}
	v := math.Round(*a / *b * 100) / 100
	return &v
}

// CompareStocksInput 是 compare_stocks 的輸入。
type CompareStocksInput struct {
	Symbols []string `json:"symbols"`
}

// compareStocksSchema 描述 compare_stocks 的輸入形狀。
func compareStocksSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"symbols": {
				Type: "array", MinItems: ptr(2), MaxItems: ptr(5), Items: symbolSchema(),
				Description: "股票代號 2～5 檔,例如 [\"2330\",\"2454\"]",
			},
		},
		Required: []string{"symbols"},
	}
}

// compareStocksToolset 綁定資料來源與記錄函式。
type compareStocksToolset struct {
	cq   CompareQuerier
	logf func(string, ...any)
}

// compareStocks 執行 compare_stocks。
func (ts *compareStocksToolset) compareStocks(ctx context.Context, _ *mcp.CallToolRequest, in CompareStocksInput) (*mcp.CallToolResult, any, error) {
	if len(in.Symbols) < 2 || len(in.Symbols) > 5 {
		return nil, nil, fmt.Errorf("symbols 必須是 2 至 5 檔")
	}
	symbols := make([]string, 0, len(in.Symbols))
	for _, raw := range in.Symbols {
		symbol, err := normalizeSymbol(raw)
		if err != nil {
			return nil, nil, err
		}
		for _, seen := range symbols {
			if seen == symbol {
				return nil, nil, fmt.Errorf("symbols 不可重複:%s", symbol)
			}
		}
		symbols = append(symbols, symbol)
	}
	result, err := ts.cq.CompareStocks(ctx, symbols)
	if errors.Is(err, ErrStockNotFound) {
		return nil, nil, fmt.Errorf("查無股票 %s", strings.SplitN(err.Error(), ":", 2)[0])
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		ts.logf("compare_stocks 逾時或已取消:%v", err)
		return nil, nil, fmt.Errorf("查詢逾時或已取消,請稍後再試")
	}
	if err != nil {
		ts.logf("工具 compare_stocks 執行失敗:%v", err)
		return nil, nil, fmt.Errorf("%s", errInternal)
	}
	return textResult(compareStocksSummary(result)), result, nil
}

// compareStocksSummary 組出給模型閱讀的文字摘要:每檔一行。
func compareStocksSummary(r *StockComparison) string {
	var b summaryBuilder
	b.writeString("股票比較(本益比用近四季 EPS,年化報酬含息):")
	for _, s := range r.Stocks {
		b.printf("\n- %s %s:收盤 %s(%s,%s)、本益比 %s、股價淨值比 %s、ROE %s、估值 %s(%s)",
			s.StockSymbol, s.Name, displayFloat(s.ClosingPrice), displayString(s.Date), displayPercent(s.ChangeRange),
			displayFloat(s.PriceEarningsRatio), displayFloat(s.PriceBookRatio), displayPercent(s.ReturnOnEquity),
			displayString(s.ValuationBand), displayPercent(s.ValuationPercentage))
		for _, period := range compareCagrPeriods {
			b.printf("、%s %s", period, displayWithUnit(parsePercent(s.CagrPercent[period]), "%"))
		}
		if len(s.Warnings) > 0 {
			b.printf("(%s)", strings.Join(s.Warnings, "、"))
		}
	}
	b.printf("\n免責聲明:%s", r.Disclaimer)
	return b.String()
}

// parsePercent 把 CAGR 的十進位字串轉成數值;nil 或無法解析時回傳 nil。
func parsePercent(raw *string) *float64 {
	if raw == nil {
		return nil
	}
	v, err := strconv.ParseFloat(*raw, 64)
	if err != nil {
		return nil
	}
	v = math.Round(v*100) / 100
	return &v
}
