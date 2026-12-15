package main

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const performanceTitle = "此 Key 最近一次"

// 与本机 Codex 的会话速度、趋势和悬浮窗分开，永远只显示同一次请求的数据。
type performanceReading struct {
	status                        string
	tps, output, generation, ttft string
}

func newPerformanceReading(p *quotaclient.Performance, err error) performanceReading {
	switch {
	case errors.Is(err, quotaclient.ErrPerformanceUnavailable):
		return performanceReading{status: "服务器未开通性能查询"}
	case err != nil:
		return performanceReading{status: "暂时无法获取性能数据"}
	case p == nil:
		return performanceReading{status: "暂无成功请求"}
	}
	output := "—"
	if p.OutputTokens != nil {
		output = exactTokens(*p.OutputTokens)
	}
	return performanceReading{
		tps:        performanceTPS(p.OutputTokens, p.GenerationMS),
		output:     output,
		generation: performanceTime(p.GenerationMS),
		ttft:       performanceTime(p.TTFTMS),
	}
}

func (p performanceReading) description() string {
	if p.status != "" {
		return performanceTitle + "请求，" + p.status + "。"
	}
	if p.tps == "" {
		return ""
	}
	return fmt.Sprintf("%s请求，输出 %s Token，速度 %s TPS，生成耗时 %s，首字延迟 %s。", performanceTitle, p.output, p.tps, p.generation, p.ttft)
}

func performanceTPS(tokens, ms *int64) string {
	if tokens == nil || ms == nil || *tokens <= 0 || *ms <= 0 {
		return "—"
	}
	// 每秒的十分之一为显示精度。先用完整余数判断上限，再四舍五入。
	hi, lo := bits.Mul64(uint64(*tokens), 10_000)
	d := uint64(*ms)
	if hi >= d { // 商超过 uint64，必然超出上限。
		return "—"
	}
	tenths, rem := bits.Div64(hi, lo, d)
	if tenths > 30_000 || (tenths == 30_000 && rem > 0) {
		return "—"
	}
	if tenths == 0 {
		return "<0.1"
	}
	if rem*2 >= d {
		tenths++
	}
	return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
}

func performanceTime(ms *int64) string {
	if ms == nil {
		return "—"
	}
	if *ms < 1000 {
		return strconv.FormatInt(*ms, 10) + " ms"
	}
	s := fmt.Sprintf("%d.%03d", *ms/1000, *ms%1000)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".") + " s"
}
