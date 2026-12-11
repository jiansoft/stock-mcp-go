package stock

import (
	"fmt"
	"math"

	"github.com/google/jsonschema-go/jsonschema"
)

// 回測的基本面條件:月營收與季報,只用換股當天已公布的資料(Data API 依法定公布期限判斷)。

// BacktestFundamentals 是回測的基本面門檻;nil、0(連續月數)與 false(三率三升、營收新高、自由現金流)代表不篩選。
type BacktestFundamentals struct {
	MinRevenueYoYPercent      *float64
	MinRevenueYoYStreak       int
	MinRevenueYoY3mPercent    *float64
	MinEPS                    *float64
	MinROEPercent             *float64
	MinGrossMarginPercent     *float64
	MinOperatingMarginPercent *float64
	MarginsYoYUp              bool
	MaxDebtRatioPercent       *float64
	RevenueRecord             bool
	MinMonthlyRevenue         *float64
	PositiveFreeCashFlow      bool
	MaxPE                     *float64
	MaxPB                     *float64
	// MinMajorChange 是換股前已公布的集保千張大戶持股比例,最近一週相對 MajorChangeWeeks 週前的變化下限(百分點);
	// nil 為不篩選,週數 0 代表沿用 Data API 預設的 4 週。
	MinMajorChange   *float64
	MajorChangeWeeks int
	// MinHolder400Change 是 400 張以上大戶持股比例的同樣變化下限(百分點,回看週數同 MajorChangeWeeks);nil 為不篩選。
	MinHolder400Change *float64
	// MaxMarginChangePercent 是融資餘額最近一筆對往前第 20 筆的變化率上限(%;換股日只用前一個交易日以前的資料);nil 為不篩選。
	MaxMarginChangePercent *float64
	// MaxPEG 是 PEG(換股當天本益比 ÷ 換股日已公布最近一季的近四季 EPS 成長率)上限;nil 為不篩選。
	MaxPEG *float64
	// MaxVolatilityPercent、MaxBeta 是換股當天近 240 筆日線的年化波動度(%)與對加權指數 beta 上限;nil 為不篩選。
	MaxVolatilityPercent *float64
	MaxBeta              *float64
	// MaxBias240 是換股當天年線乖離率(%)上限;nil 為不篩選。
	MaxBias240 *float64
	// MinMarketCap 是換股當天市值(億元)下限:收盤 × 換股日已公布最近一季的股數(沒有時用目前發行股數);nil 為不篩選。
	MinMarketCap *float64
	// MinProfitYears 是連續獲利年數下限:換股當天已公布的年度 EPS 從最新年度往回連續大於 0 的年數(1 至 30);0 為不篩選。
	MinProfitYears int
	// MaxPBPercentile 是換股當天股價淨值比在自身近 5 年的百分位上限(0 至 100,0 為 5 年最低);nil 為不篩選。
	MaxPBPercentile *float64
	// MinRDRatioPercent 是換股日已公布的近四季研發費用率(%)下限;nil 為不篩選。
	MinRDRatioPercent *float64
	// MaxPEPBProduct 是換股當天本益比 × 股價淨值比上限(葛拉漢);nil 為不篩選。
	MaxPEPBProduct *float64
	// MinCurrentRatio 是換股日已公布最新一季的流動比率(倍)下限;nil 為不篩選。
	MinCurrentRatio *float64
	// MinROEYears 是年度 ROE 連續達標年數下限(1 至 10,0 為不指定;須搭配 MinAnnualROEPercent,只設門檻時 Data API 看 1 年)。
	MinROEYears int
	// MinAnnualROEPercent 是年度 ROE 門檻(%);nil 為不篩選。
	MinAnnualROEPercent *float64
	// MaxPSR 是 PSR(市值 ÷ 近 12 個月營收)上限(倍);nil 為不篩選。
	MaxPSR *float64
	// MinAvgNetMargin3Y 是近 3 年平均稅後淨利率下限(%);nil 為不篩選。
	MinAvgNetMargin3Y *float64
	// MinEPSYoYPercent、MinAnnualEPSGrowthPercent、NewHighDays 是 CANSLIM 的 C、A、N:已公布的最近一季單季 EPS
	// 年增率下限、已公布的近 3 年每年 EPS 年增率下限,以及換股日往前幾個日曆天內創過 52 週新高(0 為不篩)。
	MinEPSYoYPercent          *float64
	MinAnnualEPSGrowthPercent *float64
	NewHighDays               int
	// MinFScore 是換股當天已公布的最近一個年度 Piotroski F 分數下限(0 至 9);nil 為不篩選。
	MinFScore *int
	// MinDividendYieldPercent、MinFillRatePercent、MaxAvgFillDays、MinDividendYears 是存股條件:換股當天的現金殖利率下限、
	// 近 5 年填息率下限、平均填息天數上限與連續配息年數下限(nil 與 0 為不篩),只用換股當天已發生的除息。
	MinDividendYieldPercent *float64
	MinFillRatePercent      *float64
	MaxAvgFillDays          *float64
	MinDividendYears        int
	// MinRevenueAccelerationMonths 是營收加速月數下限:已公布的月營收從最新月往回,年增率逐月高於前一個月(月份相連)
	// 的月數(1 至 11);0 為不篩選。
	MinRevenueAccelerationMonths int
	// MinDividendGrowthYears 是股利成長年數下限:換股年以前的完整年度現金股利合計,從換股年前一年往回每年不低於
	// 前一年(年度相連)的年數(1 至 30);0 為不篩選。
	MinDividendGrowthYears int
	// TrendTemplate 為 true 時只選換股當天符合 Minervini 趨勢模板(MA20 > MA60 > MA120 > MA240、收盤站上 MA240、不低於 52 週最高價的 75% 且比 52 週最低價高 30% 以上)的股票。
	TrendTemplate bool
}

// backtestFundamentalSchemas 回傳基本面門檻參數的 schema,加進回測類工具的輸入。
//
// 六個回測類工具各帶一份,說明只寫選股者要知道的;共同規則(只用換股日已公布的資料、只篩新買進)寫在
// [screenBacktestSchema] 的整體說明,範圍由 minimum/maximum 表達,不在文字裡重複。
func backtestFundamentalSchemas() map[string]*jsonschema.Schema {
	return map[string]*jsonschema.Schema{
		"min_revenue_yoy_percent": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(10000.0),
			Description: "最近一個月營收年增率下限(%)",
		},
		"min_revenue_yoy_streak": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(12.0),
			Description: "月營收連續年增月數下限",
		},
		"min_revenue_yoy_3m_percent": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(10000.0),
			Description: "最近 3 個月合計營收年增率下限(%)",
		},
		"min_eps": {
			Type: "number", Minimum: ptr(-10000.0), Maximum: ptr(10000.0),
			Description: "最近一季 EPS 下限(元);季報在法定期限隔天起才採用(5/16、8/15、11/15、隔年 4/1),落後超過 3 季不用,2018 年起",
		},
		"min_roe_percent": {
			Type: "number", Minimum: ptr(-10000.0), Maximum: ptr(10000.0),
			Description: "最近一季 ROE 下限(%),採用時點同 min_eps",
		},
		"min_gross_margin_percent": {
			Type: "number", Minimum: ptr(-10000.0), Maximum: ptr(100.0),
			Description: "最近一季單季毛利率下限(%)",
		},
		"min_operating_margin_percent": {
			Type: "number", Minimum: ptr(-10000.0), Maximum: ptr(100.0),
			Description: "最近一季單季營業利益率下限(%)",
		},
		"margins_yoy_up": {
			Type:        "boolean",
			Description: "三率三升:最近一季毛利率、營業利益率、稅後淨利率都高於去年同季",
		},
		"max_debt_ratio_percent": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(1000.0),
			Description: "最近一季負債比上限(%)",
		},
		"trend_template": {
			Type:        "boolean",
			Description: "Minervini 趨勢模板:MA20>MA60>MA120>MA240、收盤站上 MA240、距 52 週高點 25% 內且比 52 週低點高 30% 以上",
		},
		"revenue_record": {
			Type:        "boolean",
			Description: "最新月營收創歷史新高(之前至少 12 個月)",
		},
		"min_monthly_revenue": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(1e12),
			Description: "最近一個月營收下限(千元,100000 為 1 億元),排除低基期失真的小公司",
		},
		"positive_free_cash_flow": {
			Type:        "boolean",
			Description: "近四季自由現金流合計為正",
		},
		"max_pe": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(10000.0),
			Description: "官方本益比上限(倍);虧損或沒有資料的不通過",
		},
		"max_pb": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(1000.0),
			Description: "官方股價淨值比上限(倍)",
		},
		"min_major_change": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(100.0),
			Description: "千張大戶持股比例近 major_change_weeks 週變化下限(百分點);資料 2023-07-14 起,from 要晚於該日加回看週數",
		},
		"major_change_weeks": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(12.0),
			Description: "min_major_change 與 min_holder_400_change 的回看週數(預設 4)",
		},
		"min_holder_400_change": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(100.0),
			Description: "400 張以上大戶持股比例變化下限(百分點),規則同 min_major_change",
		},
		"max_margin_change_percent": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(1000.0),
			Description: "融資餘額近 20 個交易日變化率上限(%),例如 -5 代表至少減少 5%",
		},
		"max_peg": {
			Type: "number", Minimum: ptr(0.01), Maximum: ptr(10.0),
			Description: "PEG 上限:本益比 ÷ 近四季 EPS 成長率;虧損、衰退或成長逾 100% 的不通過",
		},
		"max_volatility_percent": {
			Type: "number", Minimum: ptr(1.0), Maximum: ptr(200.0),
			Description: "近 240 日年化波動度上限(%;0050 約 20～30)",
		},
		"max_beta": {
			Type: "number", Minimum: ptr(-5.0), Maximum: ptr(5.0),
			Description: "近 240 日對加權指數的 beta 上限",
		},
		"max_bias240": {
			Type: "number", Minimum: ptr(-90.0), Maximum: ptr(100.0),
			Description: "年線乖離率上限(%),例如 -15 只選跌破年線 15% 以上的(均值回歸);建議搭配 min_f_score",
		},
		"min_market_cap": {
			Type: "number", Minimum: ptr(1.0), Maximum: ptr(1000000.0),
			Description: "市值下限(億元)",
		},
		"min_profit_years": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(30.0),
			Description: "年度 EPS 連續為正的年數下限;2015 年起才完整,早期換股日數得到的年數較少",
		},
		"max_pe_pb_product": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(1000.0),
			Description: "本益比 × 淨值比上限(葛拉漢標準 22.5)",
		},
		"min_current_ratio": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(100.0),
			Description: "最近一季流動比率下限(倍,葛拉漢標準 2);金融業一律不通過",
		},
		"min_roe_years": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(10.0),
			Description: "年度 ROE 連續達 min_annual_roe_percent 的年數下限(巴菲特);2015 年起才完整",
		},
		"min_annual_roe_percent": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(100.0),
			Description: "年度 ROE 門檻(%),搭配 min_roe_years;單獨使用只看最新年度",
		},
		"max_psr": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(100.0),
			Description: "PSR 上限(倍):市值 ÷ 近 12 個月營收(費雪常用 1～3)",
		},
		"min_avg_net_margin_3y": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(100.0),
			Description: "近 3 個年度平均稅後淨利率下限(%)",
		},
		"min_rd_ratio_percent": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(100.0),
			Description: "近四季研發費用 ÷ 營收下限(%)",
		},
		"max_pb_percentile": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(100.0),
			Description: "淨值比在自身近 5 年的百分位上限(0 最便宜)",
		},
		"min_eps_yoy_percent": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(10000.0),
			Description: "最近一季 EPS 對去年同季成長率下限(%,CANSLIM 的 C);去年同季 ≤ 0 的不通過",
		},
		"min_annual_eps_growth_percent": {
			Type: "number", Minimum: ptr(-100.0), Maximum: ptr(10000.0),
			Description: "近 3 年每年 EPS 年增率的最低值下限(%,CANSLIM 的 A)",
		},
		"new_high_days": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(365.0),
			Description: "近 N 個日曆天內創過 52 週新高(CANSLIM 的 N;2019 年起)",
		},
		"min_f_score": {
			Type: "integer", Minimum: ptr(0.0), Maximum: ptr(9.0),
			Description: "最近年度 Piotroski F 分數下限(7 以上常見於價值選股)",
		},
		"min_revenue_acceleration_months": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(11.0),
			Description: "營收加速:月營收年增率逐月提高的月數下限",
		},
		"min_dividend_yield_percent": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(100.0),
			Description: "現金殖利率下限(%):近一年現金股利 ÷ 收盤;已停止配息的不通過",
		},
		"min_fill_rate_percent": {
			Type: "number", Minimum: ptr(0.0), Maximum: ptr(100.0),
			Description: "近 5 年填息率下限(%):除息後 120 個交易日內填息的比例",
		},
		"max_avg_fill_days": {
			Type: "number", Minimum: ptr(1.0), Maximum: ptr(120.0),
			Description: "近 5 年已填息者平均填息天數上限(交易日)",
		},
		"min_dividend_years": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(30.0),
			Description: "連續配發現金股利年數下限",
		},
		"min_dividend_growth_years": {
			Type: "integer", Minimum: ptr(1.0), Maximum: ptr(30.0),
			Description: "現金股利連續不減少的年數下限(股利貴族)",
		},
	}
}

// validate 檢查基本面門檻的範圍(與 Data API 相同)。
func (f BacktestFundamentals) validate() error {
	for _, bound := range []struct {
		name     string
		value    *float64
		min, max float64
	}{
		{"min_revenue_yoy_percent", f.MinRevenueYoYPercent, -100, 10000},
		{"min_revenue_yoy_3m_percent", f.MinRevenueYoY3mPercent, -100, 10000},
		{"min_eps", f.MinEPS, -10000, 10000},
		{"min_roe_percent", f.MinROEPercent, -10000, 10000},
		{"min_gross_margin_percent", f.MinGrossMarginPercent, -10000, 100},
		{"min_operating_margin_percent", f.MinOperatingMarginPercent, -10000, 100},
		{"max_debt_ratio_percent", f.MaxDebtRatioPercent, 0, 1000},
		{"min_monthly_revenue", f.MinMonthlyRevenue, 0, 1e12},
		{"max_pe", f.MaxPE, 0, 10000},
		{"max_pb", f.MaxPB, 0, 1000},
		{"min_major_change", f.MinMajorChange, -100, 100},
		{"min_holder_400_change", f.MinHolder400Change, -100, 100},
		{"max_margin_change_percent", f.MaxMarginChangePercent, -100, 1000},
		{"max_peg", f.MaxPEG, 0.01, 10},
		{"max_volatility_percent", f.MaxVolatilityPercent, 1, 200},
		{"max_beta", f.MaxBeta, -5, 5},
		{"max_bias240", f.MaxBias240, -90, 100},
		{"min_market_cap", f.MinMarketCap, 1, 1000000},
		{"max_pb_percentile", f.MaxPBPercentile, 0, 100},
		{"min_rd_ratio_percent", f.MinRDRatioPercent, 0, 100},
		{"max_pe_pb_product", f.MaxPEPBProduct, 0, 1000},
		{"min_current_ratio", f.MinCurrentRatio, 0, 100},
		{"min_annual_roe_percent", f.MinAnnualROEPercent, 0, 100},
		{"max_psr", f.MaxPSR, 0, 100},
		{"min_avg_net_margin_3y", f.MinAvgNetMargin3Y, -100, 100},
		{"min_eps_yoy_percent", f.MinEPSYoYPercent, -100, 10000},
		{"min_annual_eps_growth_percent", f.MinAnnualEPSGrowthPercent, -100, 10000},
		{"min_dividend_yield_percent", f.MinDividendYieldPercent, 0, 100},
		{"min_fill_rate_percent", f.MinFillRatePercent, 0, 100},
		{"max_avg_fill_days", f.MaxAvgFillDays, 1, 120},
	} {
		if v := bound.value; v != nil && (math.IsNaN(*v) || *v < bound.min || *v > bound.max) {
			return fmt.Errorf("參數 %s 必須介於 %s 到 %s 之間", bound.name, formatFloat(bound.min), formatFloat(bound.max))
		}
	}
	if f.MinRevenueYoYStreak != 0 && (f.MinRevenueYoYStreak < 1 || f.MinRevenueYoYStreak > 12) {
		return fmt.Errorf("參數 min_revenue_yoy_streak 必須介於 1 到 12 之間")
	}
	if f.MajorChangeWeeks != 0 && (f.MajorChangeWeeks < 1 || f.MajorChangeWeeks > 12) {
		return fmt.Errorf("參數 major_change_weeks 必須介於 1 到 12 之間")
	}
	if f.NewHighDays != 0 && (f.NewHighDays < 1 || f.NewHighDays > 365) {
		return fmt.Errorf("參數 new_high_days 必須介於 1 到 365 之間")
	}
	if f.MinFScore != nil && (*f.MinFScore < 0 || *f.MinFScore > 9) {
		return fmt.Errorf("參數 min_f_score 必須介於 0 到 9 之間")
	}
	if f.MinRevenueAccelerationMonths != 0 && (f.MinRevenueAccelerationMonths < 1 || f.MinRevenueAccelerationMonths > 11) {
		return fmt.Errorf("參數 min_revenue_acceleration_months 必須介於 1 到 11 之間")
	}
	if f.MinDividendGrowthYears != 0 && (f.MinDividendGrowthYears < 1 || f.MinDividendGrowthYears > 30) {
		return fmt.Errorf("參數 min_dividend_growth_years 必須介於 1 到 30 之間")
	}
	if f.MinProfitYears != 0 && (f.MinProfitYears < 1 || f.MinProfitYears > 30) {
		return fmt.Errorf("參數 min_profit_years 必須介於 1 到 30 之間")
	}
	if err := validateROEYears(f.MinROEYears, f.MinAnnualROEPercent); err != nil {
		return err
	}
	if f.MinDividendYears != 0 && (f.MinDividendYears < 1 || f.MinDividendYears > 30) {
		return fmt.Errorf("參數 min_dividend_years 必須介於 1 到 30 之間")
	}
	return nil
}

// set 把有設定的門檻加進 query string。
func (f BacktestFundamentals) set(values interface{ Set(key, value string) }) {
	for key, value := range map[string]*float64{
		"min_revenue_yoy_percent": f.MinRevenueYoYPercent, "min_revenue_yoy_3m_percent": f.MinRevenueYoY3mPercent,
		"min_eps": f.MinEPS, "min_roe_percent": f.MinROEPercent,
		"min_gross_margin_percent": f.MinGrossMarginPercent, "min_operating_margin_percent": f.MinOperatingMarginPercent,
		"max_debt_ratio_percent": f.MaxDebtRatioPercent, "min_monthly_revenue": f.MinMonthlyRevenue,
		"max_pe": f.MaxPE, "max_pb": f.MaxPB, "min_major_change": f.MinMajorChange,
		"min_holder_400_change": f.MinHolder400Change, "max_margin_change_percent": f.MaxMarginChangePercent,
		"max_peg":                f.MaxPEG,
		"max_volatility_percent": f.MaxVolatilityPercent, "max_beta": f.MaxBeta,
		"max_bias240": f.MaxBias240, "min_market_cap": f.MinMarketCap, "max_pb_percentile": f.MaxPBPercentile,
		"max_pe_pb_product": f.MaxPEPBProduct, "min_current_ratio": f.MinCurrentRatio, "min_annual_roe_percent": f.MinAnnualROEPercent,
		"max_psr": f.MaxPSR, "min_avg_net_margin_3y": f.MinAvgNetMargin3Y,
		"min_rd_ratio_percent": f.MinRDRatioPercent, "min_eps_yoy_percent": f.MinEPSYoYPercent, "min_annual_eps_growth_percent": f.MinAnnualEPSGrowthPercent,
		"min_dividend_yield_percent": f.MinDividendYieldPercent, "min_fill_rate_percent": f.MinFillRatePercent,
		"max_avg_fill_days": f.MaxAvgFillDays,
	} {
		if value != nil {
			values.Set(key, formatFloat(*value))
		}
	}
	if f.MinRevenueYoYStreak > 0 {
		values.Set("min_revenue_yoy_streak", fmt.Sprint(f.MinRevenueYoYStreak))
	}
	if f.MajorChangeWeeks > 0 {
		values.Set("major_change_weeks", fmt.Sprint(f.MajorChangeWeeks))
	}
	if f.NewHighDays > 0 {
		values.Set("new_high_days", fmt.Sprint(f.NewHighDays))
	}
	if f.MinFScore != nil {
		values.Set("min_f_score", fmt.Sprint(*f.MinFScore))
	}
	if f.MinDividendYears > 0 {
		values.Set("min_dividend_years", fmt.Sprint(f.MinDividendYears))
	}
	if f.MinRevenueAccelerationMonths > 0 {
		values.Set("min_revenue_acceleration_months", fmt.Sprint(f.MinRevenueAccelerationMonths))
	}
	if f.MinDividendGrowthYears > 0 {
		values.Set("min_dividend_growth_years", fmt.Sprint(f.MinDividendGrowthYears))
	}
	if f.MinProfitYears > 0 {
		values.Set("min_profit_years", fmt.Sprint(f.MinProfitYears))
	}
	if f.MinROEYears > 0 {
		values.Set("min_roe_years", fmt.Sprint(f.MinROEYears))
	}
	if f.MarginsYoYUp {
		values.Set("margins_yoy_up", "true")
	}
	if f.RevenueRecord {
		values.Set("revenue_record", "true")
	}
	if f.TrendTemplate {
		values.Set("trend_template", "true")
	}
	if f.PositiveFreeCashFlow {
		values.Set("positive_free_cash_flow", "true")
	}
}

// revenueScaleCashTexts 描述月營收下限與近四季自由現金流條件;nil 與 false 代表不篩選。
func revenueScaleCashTexts(minMonthlyRevenue *float64, positiveFreeCashFlow bool) []string {
	var filters []string
	if minMonthlyRevenue != nil {
		filters = append(filters, "已公布的最新月營收 ≥ "+thousandsToHundredMillion(minMonthlyRevenue))
	}
	if positiveFreeCashFlow {
		filters = append(filters, "已公布的近四季自由現金流為正")
	}
	return filters
}

// valuationCapTexts 描述換股當天本益比與股價淨值比上限;nil 代表不篩選。
func valuationCapTexts(maxPE, maxPB *float64) []string {
	var filters []string
	if maxPE != nil {
		filters = append(filters, "換股當天本益比 ≤ "+formatFloat(*maxPE)+" 倍(虧損不選)")
	}
	if maxPB != nil {
		filters = append(filters, "換股當天股價淨值比 ≤ "+formatFloat(*maxPB)+" 倍")
	}
	return filters
}

// bias240Texts 描述年線乖離率上限;nil 代表不篩選。
func bias240Texts(maxBias *float64) []string {
	if maxBias == nil {
		return nil
	}
	return []string{"年線乖離率 ≤ " + formatFloat(*maxBias) + "%"}
}

// pbPercentileTexts 描述股價淨值比近 5 年百分位上限;nil 代表不篩選。
func pbPercentileTexts(maxPercentile *float64) []string {
	if maxPercentile == nil {
		return nil
	}
	return []string{"股價淨值比位於近 5 年第 " + formatFloat(*maxPercentile) + " 百分位以下"}
}

// grahamTexts 描述葛拉漢的本益比 × 股價淨值比上限與流動比率下限;nil 代表不篩選。
func grahamTexts(maxProduct, minCurrentRatio *float64) []string {
	var texts []string
	if maxProduct != nil {
		texts = append(texts, "本益比 × 股價淨值比 ≤ "+formatFloat(*maxProduct))
	}
	if minCurrentRatio != nil {
		texts = append(texts, "流動比率 ≥ "+formatFloat(*minCurrentRatio)+" 倍")
	}
	return texts
}

// fisherTexts 描述 PSR 上限與近 3 年平均稅後淨利率下限;nil 代表不篩選。
func fisherTexts(maxPSR, minNetMargin *float64) []string {
	var texts []string
	if maxPSR != nil {
		texts = append(texts, "PSR ≤ "+formatFloat(*maxPSR)+" 倍")
	}
	if minNetMargin != nil {
		texts = append(texts, "近 3 年平均稅後淨利率 ≥ "+formatFloat(*minNetMargin)+"%")
	}
	return texts
}

// validateROEYears 檢查年度 ROE 連續達標年數(0 為不指定)的範圍,且有年數時必須有門檻。
func validateROEYears(years int, threshold *float64) error {
	if years != 0 && (years < 1 || years > 10) {
		return fmt.Errorf("參數 min_roe_years 必須介於 1 到 10 之間")
	}
	if years != 0 && threshold == nil {
		return fmt.Errorf("參數 min_roe_years 需搭配 min_annual_roe_percent")
	}
	return nil
}

// roeTexts 描述年度 ROE 連續達標條件;沒有門檻時回 nil,沒有年數時為最新一個年度。
func roeTexts(years int, threshold *float64) []string {
	if threshold == nil {
		return nil
	}
	if years <= 1 {
		return []string{"最新年度 ROE ≥ " + formatFloat(*threshold) + "%"}
	}
	return []string{"年度 ROE 連續 " + fmt.Sprint(years) + " 年 ≥ " + formatFloat(*threshold) + "%"}
}

// rdRatioTexts 描述近四季研發費用率下限;nil 代表不篩選。
func rdRatioTexts(minRatio *float64) []string {
	if minRatio == nil {
		return nil
	}
	return []string{"近四季研發費用率 ≥ " + formatFloat(*minRatio) + "%"}
}

// steadyTexts 描述安心存股的市值下限與連續獲利年數;nil 與 0 代表不篩選。
func steadyTexts(minMarketCap *float64, minProfitYears int) []string {
	var filters []string
	if minMarketCap != nil {
		filters = append(filters, "市值 ≥ "+formatFloat(*minMarketCap)+" 億元")
	}
	if minProfitYears > 0 {
		filters = append(filters, fmt.Sprintf("已公布的年度 EPS 連續 %d 年為正", minProfitYears))
	}
	return filters
}

// lowVolatilityTexts 描述年化波動度與 beta 上限;nil 代表不篩選。
func lowVolatilityTexts(maxVolatility, maxBeta *float64) []string {
	var filters []string
	if maxVolatility != nil {
		filters = append(filters, "近 240 日年化波動度 ≤ "+formatFloat(*maxVolatility)+"%")
	}
	if maxBeta != nil {
		filters = append(filters, "beta(對加權指數)≤ "+formatFloat(*maxBeta))
	}
	return filters
}

// pegTexts 描述 PEG 上限;nil 代表不篩選。
func pegTexts(maxPEG *float64) []string {
	if maxPEG == nil {
		return nil
	}
	return []string{"PEG(本益比 ÷ 近四季 EPS 成長率)≤ " + formatFloat(*maxPEG) + "(虧損、衰退或成長逾 100% 不選)"}
}

// defaultMajorChangeWeeks 是 Data API 的 major_change_weeks 預設值。
const defaultMajorChangeWeeks = 4

// majorChangeTexts 描述千張大戶持股比例變化條件;minChange 為 nil 代表不篩選,週數 0 為預設 4 週。
func majorChangeTexts(minChange *float64, weeks int) []string {
	if minChange == nil {
		return nil
	}
	if weeks <= 0 {
		weeks = defaultMajorChangeWeeks
	}
	return []string{fmt.Sprintf("千張大戶持股比例近 %d 週變化 ≥ %s 個百分點(換股前已公布的週)", weeks, formatFloat(*minChange))}
}

// chipConcentrationTexts 描述籌碼集中條件(400 張大戶比例變化下限、融資餘額變化上限);nil 代表不篩選,週數 0 為預設 4 週。
func chipConcentrationTexts(holder400 *float64, weeks int, margin *float64) []string {
	var filters []string
	if holder400 != nil {
		if weeks <= 0 {
			weeks = defaultMajorChangeWeeks
		}
		filters = append(filters, fmt.Sprintf("400 張大戶持股比例近 %d 週變化 ≥ %s 個百分點(換股前已公布的週)", weeks, formatFloat(*holder400)))
	}
	if margin != nil {
		filters = append(filters, fmt.Sprintf("融資餘額近 20 筆變化 ≤ %s%%(換股日前一個交易日以前)", formatFloat(*margin)))
	}
	return filters
}

// canslimTexts 描述 CANSLIM 的 C、A、N 條件;nil 與 0 代表不篩選。
func canslimTexts(epsYoY, annualGrowth *float64, newHighDays int) []string {
	var filters []string
	if epsYoY != nil {
		filters = append(filters, fmt.Sprintf("已公布的最近一季單季 EPS 年增 ≥ %s%%", formatFloat(*epsYoY)))
	}
	if annualGrowth != nil {
		filters = append(filters, fmt.Sprintf("已公布的近 3 年每年 EPS 年增 ≥ %s%%", formatFloat(*annualGrowth)))
	}
	if newHighDays > 0 {
		filters = append(filters, fmt.Sprintf("近 %d 天內創 52 週新高", newHighDays))
	}
	return filters
}

// fScoreTexts 描述已公布年度 F 分數下限;nil 代表不篩選。
func fScoreTexts(minFScore *int) []string {
	if minFScore == nil {
		return nil
	}
	return []string{fmt.Sprintf("已公布年度 F 分數 ≥ %d", *minFScore)}
}

// revenueAccelerationTexts 描述營收加速條件;0 代表不篩選。
func revenueAccelerationTexts(months int) []string {
	if months <= 0 {
		return nil
	}
	return []string{fmt.Sprintf("已公布的月營收年增率連續 %d 個月逐月提高", months)}
}

// dividendGrowthTexts 描述股利成長條件;0 代表不篩選。
func dividendGrowthTexts(years int) []string {
	if years <= 0 {
		return nil
	}
	return []string{fmt.Sprintf("完整年度現金股利連續 %d 年不減少", years)}
}

// trendTemplateText 是 Minervini 趨勢模板條件的說明。
const trendTemplateText = "符合 Minervini 趨勢模板(MA20 > MA60 > MA120 > MA240、收盤站上 MA240、不低於 52 週最高價的 75% 且比 52 週最低價高 30% 以上)"

// trendTemplateTexts 描述趨勢模板條件;false 代表不篩選。
func trendTemplateTexts(enabled bool) []string {
	if !enabled {
		return nil
	}
	return []string{trendTemplateText}
}

// dividendTexts 描述存股條件(殖利率、填息率、平均填息天數、連續配息年數);nil 與 0 代表不篩選。
func dividendTexts(yield, fillRate, avgFillDays *float64, years int) []string {
	var filters []string
	if yield != nil {
		filters = append(filters, fmt.Sprintf("換股當天現金殖利率 ≥ %s%%", formatFloat(*yield)))
	}
	if fillRate != nil {
		filters = append(filters, fmt.Sprintf("近 5 年填息率 ≥ %s%%", formatFloat(*fillRate)))
	}
	if avgFillDays != nil {
		filters = append(filters, fmt.Sprintf("近 5 年平均填息 ≤ %s 個交易日", formatFloat(*avgFillDays)))
	}
	if years > 0 {
		filters = append(filters, fmt.Sprintf("連續配息 ≥ %d 年", years))
	}
	return filters
}

// revenueRecordTexts 描述營收創歷史新高條件;false 代表不篩選。
func revenueRecordTexts(record bool) []string {
	if !record {
		return nil
	}
	return []string{"已公布的最新月營收創歷史新高"}
}

// fundamentalFilterTexts 描述有設定的基本面門檻;連續月數為 nil 或 0 代表不篩選。
func fundamentalFilterTexts(revenueYoY *float64, streak *int, revenue3m, eps, roe *float64) []string {
	var filters []string
	if revenueYoY != nil {
		filters = append(filters, fmt.Sprintf("已公布的最近月營收年增 ≥ %s%%", formatFloat(*revenueYoY)))
	}
	if streak != nil && *streak > 0 {
		filters = append(filters, fmt.Sprintf("月營收連續年增 ≥ %d 個月", *streak))
	}
	if revenue3m != nil {
		filters = append(filters, fmt.Sprintf("近 3 個月營收年增 ≥ %s%%", formatFloat(*revenue3m)))
	}
	if eps != nil {
		filters = append(filters, fmt.Sprintf("已公布的最近一季 EPS ≥ %s 元", formatFloat(*eps)))
	}
	if roe != nil {
		filters = append(filters, fmt.Sprintf("最近一季 ROE ≥ %s%%", formatFloat(*roe)))
	}
	return filters
}

// marginFilterTexts 描述有設定的財報三率與負債比門檻;三率三升為 false 代表不篩選。
func marginFilterTexts(gross, operating *float64, yoyUp bool, debt *float64) []string {
	var filters []string
	if gross != nil {
		filters = append(filters, fmt.Sprintf("最近一季毛利率 ≥ %s%%", formatFloat(*gross)))
	}
	if operating != nil {
		filters = append(filters, fmt.Sprintf("最近一季營業利益率 ≥ %s%%", formatFloat(*operating)))
	}
	if yoyUp {
		filters = append(filters, "三率三升(毛利率、營業利益率、淨利率都高於去年同季)")
	}
	if debt != nil {
		filters = append(filters, fmt.Sprintf("最近一季負債比 ≤ %s%%", formatFloat(*debt)))
	}
	return filters
}
