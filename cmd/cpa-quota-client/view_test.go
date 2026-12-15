package main

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestQuotaLayout(t *testing.T) {
	for n := 1; n <= 6; n++ {
		for i := 0; i < n; i++ {
			a := quotaCell(i, n)
			if a.x < 50 || a.x+a.w > 794 || a.y < 360 || a.y+a.h > 468 || a.h < 36 || a.w < 350 {
				t.Fatalf("第 %d/%d 档移出显示区：%+v", i, n, a)
			}
			for j := 0; j < i; j++ {
				b := quotaCell(j, n)
				if b.x+b.w > a.x && b.x < a.x+a.w && b.y+b.h > a.y && b.y < a.y+a.h {
					t.Fatal("额度档位重叠")
				}
			}
		}
	}
	for _, dpi := range []int{96, 120, 144, 192} {
		if got := fitDPI(dpi, 1920, 1200); got != dpi {
			t.Errorf("足够空间时不应缩小 %d 到 %d", dpi, got)
		}
		if got := fitDPI(dpi, 1024, 528); pageHeight*got/96 > 528 || pageWidth*got/96 > 1024 {
			t.Errorf("小屏未正确适配：%d", got)
		}
	}
}

func TestQuotaRowBoxesFitAmounts(t *testing.T) {
	for n := 2; n <= 6; n++ {
		for i := 0; i < n; i++ {
			cell := quotaCell(i, n)
			oldLabel, oldBar, oldValue := quotaRowBoxes(i, n, 0)
			for _, measured := range []int{60, 90, 210, 400} {
				label, bar, value := quotaRowBoxes(i, n, measured)
				if label != oldLabel || bar.x != oldBar.x || bar.y != oldBar.y || value.y != oldValue.y ||
					value.x+value.w != cell.x+cell.w || bar.x+bar.w+4 != value.x || bar.w < 24 ||
					value.w < min(measured, cell.w-148) || value.w < oldValue.w {
					t.Fatalf("额度数字、标签或进度条边界不正确: %d/%d width=%d: %+v %+v %+v", i, n, measured, label, bar, value)
				}
			}
		}
	}
}

func TestReadingReplacesRowsAcrossQueries(t *testing.T) {
	reading := resultReading([]quotaclient.Row{{Label: "累计花费", Value: "$9223372036854.775807"}}, nil)
	if len(reading.rows) != 1 || reading.rows[0].Value != "$9223372036854.775807" || reading.status != "" || reading.updated.IsZero() {
		t.Fatalf("累计金额不完整: %+v", reading)
	}
	reading = resultReading(nil, nil)
	if len(reading.rows) != 0 || reading.status != panelUpgrade {
		t.Fatal("空的旧版返回应清除旧值并提示升级")
	}
	reading = resultReading(nil, errors.New("连接失败"))
	if len(reading.rows) != 0 || reading.status != "连接失败" || !reading.updated.IsZero() {
		t.Fatal("错误时不应残留旧额度")
	}
}

func TestStatsFormatting(t *testing.T) {
	for _, tc := range []struct {
		n, den int64
		want   string
		bar    float64
	}{{0, 20, "0.0", 0}, {0, 0, "—", 0}, {3, 4, "75.0", 75}, {10, 8, "125.0", 100}} {
		if got, bar := metricPercent(tc.n, tc.den); got != tc.want || bar != tc.bar {
			t.Errorf("指标 %v 显示 %s/%v", tc, got, bar)
		}
	}
	if tokens(128401) != "128,401" || tokens(1084123) != "1,084,123" || tokens(0) != "0" {
		t.Error("Token 分组错误")
	}
	if tpsText(3001) != "3001" || tpsText(100000) != "100000" || tpsText(100001) != "—" ||
		tpsText(math.NaN()) != "—" || tpsText(0.001) != "<0.1" || tpsText(72.43) != "72.4" {
		t.Error("TPS 失真")
	}
	if barPercent("0%") != 0 || barPercent("3e1%") != 30 || barPercent("101%") != 100 || barPercent("NaN") != 0 {
		t.Error("进度条未限制在 0～100")
	}
}

// 未注入个人偏好的纯数据和预览用例使用默认排序。
func (c *catalog) filter(term string) {
	c.filterOrdered(term, catalogPreferences{})
}

func TestPricePaginationAndFiltering(t *testing.T) {
	var c catalog
	for i := 0; i < priceRows; i++ {
		c.items = append(c.items, quotaclient.Price{Model: "Example"})
	}
	p := quotaclient.Price{Model: strings.Repeat("model", 20) + "-Pro", Currency: "CNY", CacheReadMicro: math.MaxInt64}
	c.items = append(c.items, p)
	c.filter("")
	if c.pages() != 2 {
		t.Fatal("分页数量错误")
	}
	c.index = 1
	item, ok := c.at(0)
	if !ok || item != p || !strings.Contains(priceDetails(item, false), "9223372036854.775807") || !strings.Contains(priceDetails(item, false), p.Model) {
		t.Fatal("末页价格精度或模型名丢失")
	}
	if _, ok := c.at(1); ok {
		t.Fatal("末页存在多余行")
	}
	c.filter(" pro ")
	if c.pages() != 1 || c.index != 0 || len(c.visible) != 1 || c.visible[0] != p {
		t.Fatal("筛选未重置页码")
	}
	c.filter("none")
	if _, ok := c.at(0); ok || c.pages() != 0 {
		t.Fatal("无匹配结果时显示了上一页")
	}
}

func TestPriceTierNavigationAndExactBounds(t *testing.T) {
	c := catalog{}
	for i := range 33 {
		p := quotaclient.Price{Model: "model-tier", Currency: "USD", ContextMode: "progressive",
			MinContextTokens: int64(i)*200000 + 1, MaxContextTokens: int64(i+1) * 200000}
		if i == 0 {
			p.MinContextTokens = 0
		}
		if i == 32 {
			p.MaxContextTokens = 0
		}
		c.items = append(c.items, p)
	}
	c.items = append(c.items, quotaclient.Price{Model: "other-tier", Currency: "USD", ContextMode: "progressive", MaxContextTokens: 1000})
	c.filter("tier")
	for i := range 33 {
		c.detail = i + 1
		if c.canStep(-1) != (i != 0) || c.canStep(1) != (i != 32) {
			t.Fatalf("第 %d 档的相邻区间不正确", i+1)
		}
	}
	c.filter("other")
	if _, ok := c.selectedPrice(); ok || len(c.visible) != 1 {
		t.Fatal("切换筛选后不应保留旧详情")
	}
	p := quotaclient.Price{Model: "max-tier", Currency: "USD", ContextMode: "progressive", MinContextTokens: 9007199254740990, MaxContextTokens: 9007199254740991, InputMicro: math.MaxInt64, InputMilli: 999999, CacheReadMicro: 1, CacheReadMilli: 1}
	for _, term := range []string{"9,007,199,254,740,990 – 9,007,199,254,740,991", "0.000000001", "9223362813482738.952224193", "999.999×"} {
		if !strings.Contains(priceDetails(p, false), term) {
			t.Fatalf("价格详情缺失精确值 %q", term)
		}
	}
}

func TestClickAndLateResults(t *testing.T) {
	var g queryGate
	if g.finish(0) {
		t.Fatal("未点查询不能收到读数")
	}
	first, a, ok := g.begin()
	if !ok {
		t.Fatal("首次点击未启动")
	}
	if _, _, ok := g.begin(); ok {
		t.Fatal("等待时双击又发起了请求")
	}
	g.invalidate() // 打开设置，或宿主退出
	if first.Err() == nil || g.finish(a) {
		t.Fatal("失效请求没有被取消")
	}
	second, b, ok := g.begin()
	if !ok || a == b || g.finish(a) || second.Err() != nil {
		t.Fatal("来自旧 Key 的延迟结果影响了新查询")
	}
	if !g.finish(b) || second.Err() == nil || g.finish(b) {
		t.Fatal("当前点击必须恰好结束一次")
	}
}

func TestQuotaReadingModeAndFallback(t *testing.T) {
	makeLimit := func(amount string, supported bool) quotaclient.Result {
		return quotaclient.Result{
			Limits:          []quotaclient.Limit{{Period: "window", WindowMinutes: 300, RemainingPercent: "0", RemainingUSD: amount}},
			AmountsIncluded: supported,
		}
	}
	a := quotaResultReading(makeLimit("0.000001", true), nil)
	if rows, status := a.displayed(false); len(rows) != 1 || rows[0].Value != "0%" || status != "" {
		t.Fatalf("百分比不是舍入前的金额: %v %q", rows, status)
	}
	if rows, status := a.displayed(true); len(rows) != 1 || rows[0].Value != "$0.000001" || status != "" {
		t.Fatalf("金额未保留原始精度: %v %q", rows, status)
	}
	a = quotaResultReading(makeLimit("", false), nil)
	if rows, status := a.displayed(true); len(rows) != 1 || rows[0].Value != "—" || rows[0].Label != "5 小时剩余" || status != "" || a.rows[0].Value != "0%" {
		t.Fatalf("旧版缺少金额时应保留同一行，以破折号替换百分比: %v %q", rows, status)
	}
	a = quotaResultReading(quotaclient.Result{Limits: []quotaclient.Limit{}, SpentUSD: "5.25"}, nil)
	if rows, status := a.displayed(true); len(rows) != 1 || rows[0].Label != "累计花费" || status != "" {
		t.Fatalf("按量计费不是剩余额度: %v %q", rows, status)
	}
	a = quotaResultReading(quotaclient.Result{}, errors.New("查询失败"))
	if rows, status := a.displayed(true); len(rows) != 0 || status != "查询失败" {
		t.Fatalf("错误后不应展示旧数据: %v %q", rows, status)
	}
}

func TestQuotaV2PanelDistinguishesNoMoneyAndExhaustion(t *testing.T) {
	p := quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{}}, nil)
	for _, amount := range []bool{false, true} {
		if rows, note := p.displayed(amount); len(rows) != 0 || note != "未设置金额额度" || p.updated.IsZero() || p.metered() {
			t.Fatalf("empty monetary scope: %v %s", rows, note)
		}
	}
	p = quotaResultReading(quotaclient.Result{Limits: []quotaclient.Limit{
		{Period: "total", RemainingUSD: "0.000001"},
	}}, nil)
	if rows, note := p.displayed(false); len(rows) != 1 || rows[0].Value != "暂不可用" || note != "" || p.metered() {
		t.Fatalf("old money-only result misrepresented as metered or 0%%: %v %s", rows, note)
	}
	if rows, note := p.displayed(true); len(rows) != 1 || rows[0].Value != "$0.000001" || note != "" {
		t.Fatalf("legacy amount no longer available: %v %s", rows, note)
	}
	p = quotaResultReading(quotaclient.Result{}, errors.New("额度数据异常"))
	for _, amount := range []bool{false, true} {
		if rows, note := p.displayed(amount); len(rows) != 0 || note != "额度数据异常" || !p.updated.IsZero() {
			t.Fatalf("rejected response retained a reading: %v %s", rows, note)
		}
	}
}
