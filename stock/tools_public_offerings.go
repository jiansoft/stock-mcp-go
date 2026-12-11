// Package stock 的 get_public_offerings 工具:查詢新股公開申購(抽籤)清單。
//
// 資料來自 stock_rust Data API 的 GET /api/v1/market/public-offerings;清單含申購中、
// 即將開始申購,以及抽籤日在最近 recent_days 天內的已截止項目。
package stock

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// PublicOffering 是一筆公開申購;價格單位為元,日期為 YYYY-MM-DD,沒有資料時為 nil。
type PublicOffering struct {
	StockSymbol           string   `json:"stock_symbol"`
	Name                  string   `json:"name"`
	Market                string   `json:"market"`
	Status                string   `json:"status"`
	StatusLabel           string   `json:"status_label"`
	OfferingPrice         *float64 `json:"offering_price"`
	OfferingPriceFinal    bool     `json:"offering_price_final"`
	ReferencePrice        *float64 `json:"reference_price"`
	Premium               *float64 `json:"premium"`
	PremiumPercent        *float64 `json:"premium_percent"`
	ExpectedProfit        *float64 `json:"expected_profit"`
	SubscriptionShares    *int64   `json:"subscription_shares"`
	UnderwritingShares    *int64   `json:"underwriting_shares"`
	OfferingStartDate     *string  `json:"offering_start_date"`
	OfferingEndDate       *string  `json:"offering_end_date"`
	PaymentDate           *string  `json:"payment_date"`
	DrawingDate           *string  `json:"drawing_date"`
	RefundDate            *string  `json:"refund_date"`
	IssueDate             *string  `json:"issue_date"`
	LeadUnderwriter       string   `json:"lead_underwriter"`
	QualifiedApplications *int64   `json:"qualified_applications"`
	WinningRate           *float64 `json:"winning_rate"`
}

// PublicOfferingsEnvelope 是 public-offerings endpoint 的完整回應。
type PublicOfferingsEnvelope struct {
	DataAsOf  string           `json:"data_as_of"`
	Offerings []PublicOffering `json:"offerings"`
}

// PublicOfferingsQuerier 是 get_public_offerings 對資料來源的需求介面;只有 *APIClient 實作。
type PublicOfferingsQuerier interface {
	PublicOfferings(ctx context.Context, recentDays int) (*PublicOfferingsEnvelope, error)
}

// PublicOfferings 查詢公開申購清單;recentDays 小於 0 代表採用 Data API 預設(14 天)。
func (c *APIClient) PublicOfferings(ctx context.Context, recentDays int) (*PublicOfferingsEnvelope, error) {
	path := "/api/v1/market/public-offerings"
	if recentDays >= 0 {
		path += "?" + url.Values{"recent_days": {strconv.Itoa(recentDays)}}.Encode()
	}
	var body PublicOfferingsEnvelope
	if err := c.get(ctx, path, &body); err != nil {
		return nil, err
	}
	if body.Offerings == nil {
		body.Offerings = []PublicOffering{}
	}
	return &body, nil
}

// PublicOfferingsInput 是 get_public_offerings 的輸入;RecentDays 為 nil 時採用預設。
type PublicOfferingsInput struct {
	RecentDays *int `json:"recent_days,omitempty"`
}

// PublicOfferingsOutput 是公開申購 envelope 加上 MCP 中繼資料。
type PublicOfferingsOutput struct {
	DataKind   string `json:"data_kind"`
	IsRealtime bool   `json:"is_realtime"`
	Disclaimer string `json:"disclaimer"`
	*PublicOfferingsEnvelope
}

// publicOfferingsSchema 描述 get_public_offerings 的輸入形狀。
func publicOfferingsSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"recent_days": {
				Type: "integer", Minimum: ptr(0.0), Maximum: ptr(90.0),
				Description: "另列抽籤日在最近幾天內的已截止項目(0～90,預設 14)",
			},
		},
	}
}

// publicOfferingsToolset 綁定公開申購資料來源與記錄函式。
type publicOfferingsToolset struct {
	pq   PublicOfferingsQuerier
	logf func(string, ...any)
}

// publicOfferings 執行 get_public_offerings。
func (ts *publicOfferingsToolset) publicOfferings(ctx context.Context, _ *mcp.CallToolRequest, in PublicOfferingsInput) (*mcp.CallToolResult, any, error) {
	recentDays := -1
	if in.RecentDays != nil {
		if *in.RecentDays < 0 || *in.RecentDays > 90 {
			return nil, nil, fmt.Errorf("recent_days 必須介於 0 至 90")
		}
		recentDays = *in.RecentDays
	}
	envelope, err := ts.pq.PublicOfferings(ctx, recentDays)
	if err != nil {
		ts.logf("工具 get_public_offerings 執行失敗:%v", err)
		return nil, nil, fmt.Errorf("%s", errInternal)
	}
	return textResult(publicOfferingsSummary(envelope)), PublicOfferingsOutput{
		DataKind: "public_offerings", IsRealtime: false, Disclaimer: AnalysisDisclaimer, PublicOfferingsEnvelope: envelope,
	}, nil
}

// publicOfferingsSummary 組出給模型閱讀的文字摘要:每筆一行。
func publicOfferingsSummary(e *PublicOfferingsEnvelope) string {
	var b summaryBuilder
	if len(e.Offerings) == 0 {
		b.printf("%s 沒有申購中、即將申購或近期抽籤的公開申購。", e.DataAsOf)
		return b.String()
	}
	b.printf("公開申購(%s,共 %d 筆):", e.DataAsOf, len(e.Offerings))
	for _, o := range e.Offerings {
		price := displayFloat(o.OfferingPrice)
		if o.OfferingPrice != nil && !o.OfferingPriceFinal {
			price += "(暫定)"
		}
		b.printf("\n- %s %s(%s)%s:申購 %s～%s、抽籤 %s、撥券 %s;承銷價 %s、參考價 %s、價差 %s(%s)、中籤一件約賺 %s 元",
			o.StockSymbol, o.Name, o.Market, o.StatusLabel, displayString(o.OfferingStartDate), displayString(o.OfferingEndDate),
			displayString(o.DrawingDate), displayString(o.IssueDate), price, displayFloat(o.ReferencePrice),
			displayFloat(o.Premium), displayPercent(o.PremiumPercent), displayFloat(o.ExpectedProfit))
		if o.WinningRate != nil {
			b.printf("、中籤率 %s", displayPercent(o.WinningRate))
		}
	}
	b.printf("\n免責聲明:%s", AnalysisDisclaimer)
	return b.String()
}
