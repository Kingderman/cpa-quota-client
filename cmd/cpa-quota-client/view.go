package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/money"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const (
	pageWidth       = 844
	pageHeight      = 566
	priceRows       = 6
	panelUpgrade    = "此版本的服务端没有可显示的额度，请升级 CPA 额度插件。"
	panelNoMonetary = "未设置金额额度"
	smallBalancePct = "<0.1%"
)

type page int

const (
	overview page = iota
	prices
	settings
	allPages
)

// 布局以 96 DPI 为基准。同一份位置同时用于原生控件、自绘和离屏测试。
type rect struct{ x, y, w, h int }

type panelReading struct {
	rows                 []quotaclient.Row
	amountRows           []quotaclient.Row
	performance          performanceReading
	status               string
	updated              time.Time
	monetaryPercent      bool
	totalLimit, occupied string
}

func resultReading(rows []quotaclient.Row, err error) panelReading {
	if err != nil {
		return panelReading{status: err.Error()}
	}
	if len(rows) == 0 {
		return panelReading{status: panelUpgrade}
	}
	return panelReading{rows: rows, updated: time.Now()}
}

func quotaResultReading(result quotaclient.Result, err error) panelReading {
	if err == nil && result.NoMonetaryLimits() {
		return panelReading{status: panelNoMonetary, updated: time.Now(), monetaryPercent: true}
	}
	reading := resultReading(result.Rows(), err)
	if reading.status == "" {
		reading.amountRows = result.AmountRows()
		reading.monetaryPercent = result.MonetaryPercent()
		// 同一次查询的上限减余额包含在途预占，不能标成已结算花费或从百分比反推。
		if reading.monetaryPercent && reading.totalOnly() && len(result.Limits) == 1 {
			row := result.Limits[0]
			limit, limitErr := money.ParseUSD(row.LimitUSD)
			left, leftErr := money.ParseUSD(row.RemainingUSD)
			if limitErr == nil && leftErr == nil && limit >= left && left >= 0 {
				reading.totalLimit = "$" + row.LimitUSD
				used := (limit - left).USDString()
				whole, frac, _ := strings.Cut(used, ".")
				reading.occupied = "$" + whole + "." + frac[:2] + strings.TrimRight(frac[2:], "0")
			}
		}
	}
	return reading
}

func (p panelReading) displayed(amounts bool) ([]quotaclient.Row, string) {
	if p.status != "" {
		return nil, p.status
	}
	if len(p.rows) == 0 || p.metered() {
		return p.rows, ""
	}
	if !amounts {
		rows := p.rows
		copied := false
		for i := range rows {
			if p.smallBalance(i) {
				if !copied {
					rows, copied = slices.Clone(rows), true
				}
				rows[i].Value = smallBalancePct
			}
		}
		return rows, ""
	}
	if len(p.amountRows) != 0 {
		return p.amountRows, ""
	}
	rows := slices.Clone(p.rows)
	for i := range rows {
		rows[i].Value = "—"
	}
	return rows, ""
}

// v2 金额比例向下截断到十分位。仅修正展示值，保留供进度条和字轮使用的原始快照。
func (p panelReading) smallBalance(i int) bool {
	if !p.monetaryPercent || i < 0 || i >= len(p.rows) || i >= len(p.amountRows) || p.rows[i].Value != "0.0%" {
		return false
	}
	value := p.amountRows[i].Value
	return strings.HasPrefix(value, "$") && strings.Trim(value[1:], "0.") != ""
}

func (p panelReading) metered() bool {
	return len(p.rows) == 1 && p.rows[0].Label == "累计花费"
}

func (p panelReading) tiered() bool {
	return len(p.rows) > 0 && !p.metered() && !p.totalOnly()
}

func (p panelReading) totalOnly() bool {
	return len(p.rows) == 1 && p.rows[0].Label == "总额度剩余"
}

// 有 1 档时显示主读数，2～3 档时用整行进度条，4～6 档时排成两列。
func quotaCell(i, count int) rect {
	cols := 1
	if count > 3 {
		cols = 2
	}
	lines := (count + cols - 1) / cols
	h := 108 / lines // 底部留给当前 Key 的最近一次请求。
	return rect{50 + i%cols*388, 360 + (i/cols)*h, 744/cols - (cols-1)*16, h}
}

func quotaRowBoxes(i, count, amountWidth int) (label, bar, value rect) {
	b := quotaCell(i, count)
	y := b.y + b.h/2
	w := min(max(76, amountWidth), b.w-148)
	return rect{b.x, y - 17, 117, 34}, rect{b.x + 120, y - 3, b.w - w - 124, 6}, rect{b.x + b.w - w, y - 18, w, 36}
}

// 原样展示服务端的十进制文本，只有进度条宽度需要近似值。
func barPercent(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil || math.IsNaN(v) {
		return 0
	}
	return min(100, max(0, v))
}

func metricPercent(n, total int64) (string, float64) {
	if total <= 0 || n < 0 {
		return "—", 0
	}
	p := float64(n) / float64(total) * 100
	if p > 999.9 {
		return ">999", 100
	}
	return fmt.Sprintf("%.1f", p), min(100, p)
}

func tokens(n int64) string {
	if n >= 1_000_000_000 {
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	}
	return exactTokens(n)
}

func exactTokens(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func validTPS(v float64) bool {
	return v > 0 && v <= codexstats.MaxTPS
}

func tpsText(v float64) string {
	if !validTPS(v) {
		return "—"
	}
	if v < 0.1 {
		return "<0.1"
	}
	if v >= 1000 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

func sampleTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("01-02 15:04:05")
}

type catalog struct {
	items, visible []quotaclient.Price
	benchmark      quotaclient.PriceBenchmark
	index          int
	detail         int // 当前筛选结果中的一基序号，0 表示展示价目表。
	status         string
	unavailable    bool
	updated        time.Time
}

// 先用同步得到的完整报价确定本次基准，再把全部参考档移出可见数据源。
// 搜索、分页和详情只处理其余报价，且不会因搜索词改变基准。
func newCatalog(raw []quotaclient.Price, updated time.Time) catalog {
	benchmark := quotaclient.NewPriceBenchmark(raw)
	items := slices.DeleteFunc(slices.Clone(raw), quotaclient.Price.IsStandard)
	return catalog{items: items, benchmark: benchmark, updated: updated}
}

func (c *catalog) filterOrdered(term string, prefs catalogPreferences) {
	term = strings.ToLower(strings.TrimSpace(term))
	c.index, c.detail = 0, 0
	rows := c.items
	if term != "" {
		rows = nil
		for _, item := range c.items {
			if strings.Contains(strings.ToLower(item.Model), term) {
				rows = append(rows, item)
			}
		}
	}
	c.visible = orderedCatalog(rows, prefs.Sort, prefs.Favorites)
}

func (c catalog) pages() int { return (len(c.visible) + priceRows - 1) / priceRows }

func (c catalog) at(row int) (quotaclient.Price, bool) {
	i := c.index*priceRows + row
	if row < 0 || row >= priceRows || i < 0 || i >= len(c.visible) {
		return quotaclient.Price{}, false
	}
	return c.visible[i], true
}

func (c catalog) selectedPrice() (quotaclient.Price, bool) {
	if c.detail <= 0 || c.detail > len(c.visible) {
		return quotaclient.Price{}, false
	}
	return c.visible[c.detail-1], true
}

// 只在同一模型、币种的连续区间内翻档，不能把另一模型当成下一档。
func (c catalog) canStep(delta int) bool {
	p, ok := c.selectedPrice()
	i := c.detail - 1 + delta
	if !ok || p.ContextMode == "" || (delta != -1 && delta != 1) || i < 0 || i >= len(c.visible) {
		return false
	}
	q := c.visible[i]
	if p.Model != q.Model || p.Currency != q.Currency || p.ContextMode != q.ContextMode {
		return false
	}
	if delta < 0 {
		p, q = q, p
	}
	return p.MaxContextTokens > 0 && p.MaxContextTokens+1 == q.MinContextTokens
}

func priceMode(p quotaclient.Price) string {
	switch p.ContextMode {
	case "whole":
		return "整笔计价"
	case "progressive":
		return "分段计价"
	}
	return "统一计价"
}

func contextRange(p quotaclient.Price) string {
	switch {
	case p.ContextMode == "":
		return "全部长度"
	case p.MinContextTokens == 0:
		return "≤ " + exactTokens(p.MaxContextTokens)
	case p.MaxContextTokens == 0:
		return "≥ " + exactTokens(p.MinContextTokens)
	}
	return exactTokens(p.MinContextTokens) + " – " + exactTokens(p.MaxContextTokens)
}

type priceItem struct {
	label, base, rate, original, unit string
}

func discountText(p quotaclient.Price) string {
	if label := p.DiscountLabel(); label != "" {
		return label
	}
	return "未提供"
}

func (c catalog) ratioText(p quotaclient.Price) string {
	if ratio := c.benchmark.Label(p); ratio != "" {
		return ratio
	}
	return "—"
}

// 与详情页共用本档输出价的换算和精度；不使用输入倍率或基准模型定价。
func outputPriceText(p quotaclient.Price, rmb bool) string {
	_, current := p.DisplayPrices(quotaclient.PriceOutput, convertPriceToRMB(p, rmb))
	return current
}

func (c catalog) priceSummary(p quotaclient.Price, rmb bool) string {
	conversion := ""
	if convertPriceToRMB(p, rmb) {
		conversion = "（固定汇率 1 USD = 7 CNY）"
	}
	return fmt.Sprintf("%s，%s，当前折扣 %s，上下文长度 %s，费用倍率 %s（按本档折后输入价），输出价格 %s %s / 百万 Token%s。查看详情",
		p.Model, priceMode(p), discountText(p), contextRange(p), c.ratioText(p), outputPriceText(p, rmb), displayPriceCurrency(p, rmb), conversion)
}

func convertPriceToRMB(p quotaclient.Price, rmb bool) bool {
	return rmb && p.Currency == "USD"
}

func displayPriceCurrency(p quotaclient.Price, rmb bool) string {
	if convertPriceToRMB(p, rmb) {
		return "CNY*"
	}
	return p.Currency
}

func priceItems(p quotaclient.Price, rmb bool) [4]priceItem {
	convert := convertPriceToRMB(p, rmb)
	item := func(label string, kind quotaclient.PriceKind, micro, milli int64) priceItem {
		// 服务器返回的基础单价已经打折，不要对本档价格再打一次折。
		base := quotaclient.FormatPrice(micro)
		if convert {
			base = quotaclient.FormatUSDPriceInCNY(micro, 0)
		}
		original, current := p.DisplayPrices(kind, convert)
		return priceItem{label, base, quotaclient.FormatMultiplier(milli), original, current}
	}
	return [4]priceItem{
		item("输入", quotaclient.PriceInput, p.InputMicro, p.InputMilli),
		item("输出", quotaclient.PriceOutput, p.OutputMicro, p.OutputMilli),
		item("缓存读取", quotaclient.PriceCacheRead, p.CacheReadMicro, p.CacheReadMilli),
		item("缓存写入", quotaclient.PriceCacheCreation, p.CacheCreationMicro, p.CacheCreationMilli),
	}
}

func priceBasis(p quotaclient.Price) string {
	switch p.ContextMode {
	case "whole":
		return "单次请求的全部用量按命中的最高档计费。"
	case "progressive":
		return "各段按所占上下文长度加权计费，输出也按各段比例分摊。"
	}
	return "所有上下文长度均采用相同单价。"
}

func priceDetails(p quotaclient.Price, rmb bool) string {
	var b strings.Builder
	currency := p.Currency
	if convertPriceToRMB(p, rmb) {
		currency = "CNY，美元按固定汇率 ×7 换算"
	}
	fmt.Fprintf(&b, "%s，当前折扣 %s，%s，上下文长度 %s，每百万 Token（%s）。%s", p.Model, discountText(p), priceMode(p), contextRange(p), currency, priceBasis(p))
	for _, r := range priceItems(p, rmb) {
		fmt.Fprintf(&b, "%s 基础价 %s，倍率 %s，", r.label, r.base, r.rate)
		if r.original != "" {
			fmt.Fprintf(&b, "本档原价 %s，现价 %s。", r.original, r.unit)
		} else {
			fmt.Fprintf(&b, "本档单价 %s。", r.unit)
		}
	}
	return b.String()
}

// 使用主屏 DPI，并限制初始尺寸，避免小分辨率或超大缩放率下底部控件移出工作区。
func fitDPI(dpi, width, height int) int {
	if width <= 0 || height <= 0 {
		return dpi
	}
	return max(1, min(dpi, width*96/pageWidth, height*96/pageHeight))
}

// queryGate 只在 GUI 消息线程访问，每个通道至多有一个请求。
// 切页、编辑配置、ChatGPT 退出时取消，迟到的结果不能覆写新会话。
type queryGate struct {
	id     uint64
	cancel context.CancelFunc
}

func (q *queryGate) begin() (context.Context, uint64, bool) {
	if q.cancel != nil {
		return nil, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	q.id++
	q.cancel = cancel
	return ctx, q.id, true
}

func (q *queryGate) invalidate() {
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
}

func (q *queryGate) finish(id uint64) bool {
	if q.cancel == nil || q.id != id {
		return false
	}
	q.invalidate()
	return true
}
