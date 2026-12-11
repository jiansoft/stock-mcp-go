// get_screen_backtest 的輸入 schema,以及把等於 schema 預設值的參數清成未指定(引用具名策略時用)。

package stock

import (
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// screenBacktestSchema 描述 get_screen_backtest 的輸入形狀。
func screenBacktestSchema() *jsonschema.Schema {
	kind, indicator := signalFilterSchemas("選換股前持有天數內出現過")
	holdDays := make([]any, 0, len(backtestHoldDays))
	for _, days := range backtestHoldDays {
		holdDays = append(holdDays, days)
	}
	schema := &jsonschema.Schema{
		Type: "object",
		Description: "所有參數都是選填。選股門檻只用換股日當時已公布的資料(月營收次月 11 日起、季報法定期限隔天起、" +
			"年報隔年 4/1 起),沒有資料的股票不通過;門檻只篩新買進,不影響續抱。",
		Properties: map[string]*jsonschema.Schema{
			"preset": {
				Type:        "string",
				MaxLength:   ptr(maxPresetNameChars),
				Description: "具名策略(名稱見 list_strategy_presets):以存好的整組條件回測,另外指定的參數會覆蓋存的值",
			},
			"from": {
				Type:        "string",
				Pattern:     `^\d{4}-\d{2}-\d{2}$`,
				Description: "回測起日 YYYY-MM-DD;預設迄日往前約三年",
			},
			"to": {
				Type:        "string",
				Pattern:     `^\d{4}-\d{2}-\d{2}$`,
				Description: "回測迄日 YYYY-MM-DD;預設最新交易日,起訖最長約十年",
			},
			"hold_days": {
				Type:        "integer",
				Enum:        holdDays,
				Default:     []byte("20"),
				Description: "持有天數(交易日):每隔這麼多個交易日換股一次",
			},
			"limit": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(100.0),
				Default:     []byte("20"),
				Description: "每期最多持有幾檔:符合條件者依 rank_by 取前 N 檔",
			},
			"rank_by": {
				Type:        "string",
				Enum:        []any{"rs_score", "trade_value", "foreign_streak", "trust_streak", "revenue_yoy", "operating_margin", "pe_ratio", "pb_ratio", "magic_formula", "peg", "low_volatility", "bias240", "pb_percentile", "rd_ratio", "pe_pb_product"},
				Default:     []byte(`"rs_score"`),
				Description: "排序方式(同值再比 RS,沒有資料的排最後):rs_score 相對強度;trade_value 近 20 日均成交金額;foreign_streak／trust_streak 外資／投信連買天數;revenue_yoy 月營收年增率;operating_margin 營業利益率;rd_ratio 研發費用率;以上由高到低。pe_ratio／pb_ratio 本益比／淨值比;peg;low_volatility 年化波動度;bias240 年線乖離率;pb_percentile 淨值比近 5 年百分位;pe_pb_product 本益比×淨值比(葛拉漢);magic_formula 神奇公式(盈餘殖利率＋資本報酬率名次);以上由低到高",
			},
			"etf_weight": {
				Type:        "integer",
				Minimum:     ptr(0.0),
				Maximum:     ptr(100.0),
				Default:     []byte("0"),
				Description: "0050 核心部位(%):組合固定以這個比例持有 0050,其餘依條件選股,每期調回;大盤濾網空手時 0050 照常持有",
			},
			"weighting": {
				Type:        "string",
				Enum:        []any{"equal", "trade_value", "sqrt_trade_value"},
				Default:     []byte(`"equal"`),
				Description: "加權方式:equal 等權;trade_value 依近 20 日均成交金額(偏大型股);sqrt_trade_value 依其平方根",
			},
			"max_weight": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(100.0),
				Description: "單檔權重上限(%):超出的分給其他持股,檔數不足時剩下的放現金",
			},
			"stop_loss": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(50.0),
				Description: "停損(%):收盤比買進價跌這麼多就賣出(close 當天收盤、next_open 次一交易日開盤),到下次換股前放現金",
			},
			"trailing_stop": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(50.0),
				Description: "移動停利(%):收盤自這期最高收盤回落這麼多就賣出,規則同 stop_loss,先觸發的為準",
			},
			"keep_rank": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(200.0),
				Description: "換股緩衝(limit 至 200):上期持股仍符合條件且在前 keep_rank 名就續抱,用來降低換手",
			},
			"hold_min_rs_score": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(99.0),
				Description: "續抱條件:上期持股即使不符選股條件,RS 分數不低於此值就續抱",
			},
			"max_per_industry": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(100.0),
				Description: "產業上限:同一產業最多持有幾檔",
			},
			"rebalance_offset": {
				Type:        "integer",
				Minimum:     ptr(0.0),
				Maximum:     ptr(239.0),
				Default:     []byte("0"),
				Description: "換股日偏移(0 至 hold_days-1):起日後先跳過幾個交易日才第一次換股,用來看績效是否只是碰巧",
			},
			"min_avg_trade_value": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(100000.0),
				Description: "流動性門檻(百萬元):近 20 日平均成交金額低於此值的不新買進",
			},
			"market_filter_breadth": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(99.0),
				Description: "市場廣度濾網(%):站上 60 日均線的股票比例低於此值時這期空手(2019 年起)",
			},
			"market_filter_max_pe": {
				Type:        "number",
				Minimum:     ptr(5.0),
				Maximum:     ptr(100.0),
				Description: "大盤估值濾網(倍):市場本益比中位數高於此值時這期空手(2012 年起)",
			},
			"market_filter_pe_percentile": {
				Type:        "integer",
				Minimum:     ptr(1.0),
				Maximum:     ptr(99.0),
				Description: "相對估值濾網:市場本益比中位數達之前近 5 年第 N 百分位時這期空手",
			},
			"market_filter_ma": {
				Type:        "integer",
				Enum:        []any{20, 60, 120, 240},
				Description: "大盤濾網:加權指數收盤低於 N 日均線時這期空手;多個大盤濾網併用時都通過才持股",
			},
			"market": listedOTCMarketSchema(),
			"industry": {
				Type:        "string",
				MaxLength:   ptr(20),
				Description: "只選這個產業,需為完整名稱,例如「半導體業」",
			},
			"exclude_industry": {
				Type:        "string",
				MaxLength:   ptr(200),
				Description: "排除的產業:完整名稱,逗號分隔、最多 10 個",
			},
			"min_rs_score":       rsScoreBoundSchema("換股當天相對強度(RS)分數不低於此值(選填,1 至 99)"),
			"max_rs_score":       rsScoreBoundSchema("換股當天相對強度(RS)分數不高於此值(選填,1 至 99)"),
			"min_foreign_streak": backtestStreakSchema("外資(含外資自營商)"),
			"min_trust_streak":   backtestStreakSchema("投信"),
			"kind":               kind,
			"indicator":          indicator,
			"fee_discount": {
				Type:        "number",
				Minimum:     ptr(0.0),
				Maximum:     ptr(1.0),
				Default:     []byte("1"),
				Description: "手續費折扣(1 不打折、0.28 為 2.8 折);手續費 0.1425%、賣出另加證交稅 0.3%",
			},
			"execution_price": {
				Type:        "string",
				Enum:        []any{"close", "next_open"},
				Default:     []byte(`"close"`),
				Description: "成交價:close 換股日收盤(理想模型);next_open 次一交易日開盤(較貼近實際)",
			},
			"slippage_bps": {
				Type:        "integer",
				Minimum:     ptr(0.0),
				Maximum:     ptr(200.0),
				Default:     []byte("0"),
				Description: "單邊滑價(基點,20 代表 0.20%),買賣各計一次",
			},
		},
	}
	for name, property := range backtestFundamentalSchemas() {
		schema.Properties[name] = property
	}
	return schema
}

// backtestStreakSchema 描述換股當天法人連續買超天數下限參數。
func backtestStreakSchema(investor string) *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:        "integer",
		Minimum:     ptr(1.0),
		Maximum:     ptr(float64(maxStreakDays)),
		Description: "只選換股當天" + investor + "已連續買超至少這麼多天的股票(選填,1 至 60),算法同 get_institutional_flow_ranking",
	}
}

// withoutSchemaDefaults 把等於 schema 預設值的參數清成未指定:MCP SDK 會把 schema 的 default 填進沒給的
// 參數,引用具名策略時這些值會蓋掉策略存的條件。代價是無法用預設值本身覆蓋策略(例如策略存 limit=10
// 時傳 limit=20 會被當成沒給)。
func withoutSchemaDefaults(in ScreenBacktestInput) ScreenBacktestInput {
	if in.HoldDays == 20 {
		in.HoldDays = 0
	}
	if in.Limit == 20 {
		in.Limit = 0
	}
	if in.RankBy == "rs_score" {
		in.RankBy = ""
	}
	if in.Weighting == "equal" {
		in.Weighting = ""
	}
	if in.FeeDiscount != nil && *in.FeeDiscount == 1 {
		in.FeeDiscount = nil
	}
	if strings.TrimSpace(in.Market) == "all" {
		in.Market = ""
	}
	return in
}
