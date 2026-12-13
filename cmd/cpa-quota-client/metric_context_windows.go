package main

import (
	"fmt"
	"math"
	"strings"
)

type contextRow struct {
	title    string
	count    int64
	reported bool
	marker   color
}

func (v *metricView) categories() [6]contextRow {
	d := v.task.Breakdown
	return [6]contextRow{
		{"MCP", d.MCP, false, 0x0a8b7b},
		{"Skills", d.Skills, d.SkillsReported, 0x7d5ed8},
		{"对话", d.Conversation, false, blue},
		{"其他工具", d.Tools, false, 0xb36618},
		{"系统指令", d.Instructions, false, 0xb94d83},
		{"未归类", d.Other, false, 0x778e98},
	}
}

func (v *metricView) classified() bool {
	if !v.task.HasContext || v.task.ContextUsed <= 0 {
		return false
	}
	d := v.task.Breakdown
	return d.MCP > 0 || d.Skills > 0 || d.Conversation > 0 || d.Tools > 0 || d.Instructions > 0
}

func (v *metricView) categoryValues(i int) (string, string, float64) {
	r := v.categories()[i]
	// 缺失的已知类别不能按 0% 处理，未归类始终是可呈现的差额。
	if !v.classified() || (r.count == 0 && i != 5 && !r.reported) {
		return "—", "—", 0
	}
	p := 100 * float64(r.count) / float64(v.task.ContextUsed)
	return tokens(r.count), ratioText(p) + "%", p
}

func (v *metricView) contextText() string {
	m := metrics(v.task.Snapshot)[0]
	if !v.classified() {
		return m.display() + "。尚无可拆分的上下文记录"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s。按已用量拆分，分项为本机估算。", m.display())
	for i, r := range v.categories() {
		num, pct, _ := v.categoryValues(i)
		source := ""
		if r.reported {
			source = "（已上报）"
		}
		fmt.Fprintf(&b, "%s%s %s Token，占 %s。", r.title, source, num, pct)
	}
	return b.String()
}

func (c *canvas) drawContextFoot() {
	d := c.inspect.task.Breakdown
	note := "按本机可见内容估算，未识别的项目显示为「—」。"
	switch {
	case d.Compacted && d.Partial:
		note = "上下文已压缩，部分日志不可用。无法识别的用量计入未归类。"
	case d.Compacted:
		note = "上下文已压缩，按压缩后可识别的内容估算。"
	case d.Partial:
		note = "仅能识别部分日志内容，无法识别的用量计入未归类。"
	}
	c.text(rect{26, 528, 585, 32}, note, 13, subtle, left)
	c.rightCaption("shield", 544, "会话统计仅在本机处理")
}

func (c *canvas) drawBreakdown() {
	v := c.inspect
	s := v.task
	c.box(controls[idBreakdown].bounds, 0, backdrop)
	c.box(rect{26, 133, 252, 389}, 16, ocean)
	c.icon("layers", 55, 165, mint)
	c.text(rect{74, 145, 180, 40}, "上下文窗口", -17, white, left)
	c.arc(152, 260, 67, 0, 360, 10, 0x315e5e)
	m := metrics(s.Snapshot)[0]
	c.arc(152, 260, 67, -90, m.percent*3.6, 10, mint)
	c.number(rect{85, 226, 134, 45}, m.value+m.unit, -29, white, center)
	c.text(rect{91, 266, 122, 26}, "已占用", 13, 0xc6e8e4, center)
	amounts := [3]string{"—", "—", "—"}
	if s.HasContext {
		amounts = [3]string{tokens(s.ContextUsed), tokens(max(0, s.ContextWindow-s.ContextUsed)), tokens(s.ContextWindow)}
	}
	c.box(rect{47, 352, 210, 1}, 0, 0x35615e)
	for i, name := range []string{"已用", "剩余", "窗口上限"} {
		y := 362 + i*36
		c.text(rect{47, y, 80, 33}, name, 14, 0xc6e8e4, left)
		c.number(rect{121, y, 136, 33}, amounts[i], -17, white, right)
	}
	stamp := "等待用量记录"
	if !s.UsageAt.IsZero() {
		stamp = "记录于  " + sampleTime(s.UsageAt)
	}
	c.text(rect{47, 476, 210, 25}, stamp, 13, 0xc6e8e4, left)

	c.card(rect{294, 133, 524, 389})
	c.text(rect{315, 146, 170, 37}, "已用上下文构成", -17, ink, left)
	c.box(rect{459, 152, 80, 25}, 7, sea)
	c.text(rect{459, 152, 80, 25}, "本机估算", -13, green, center)
	c.text(rect{544, 149, 251, 31}, "各项占已用 Token 的比例", 13, subtle, right)
	c.box(rect{315, 192, 480, 1}, 0, pale)
	c.text(rect{316, 196, 169, 30}, "来源", 13, subtle, left)
	c.number(rect{597, 196, 101, 30}, "Tokens", 13, subtle, right)
	c.text(rect{706, 196, 89, 30}, "占比", 13, subtle, right)
	for i, r := range v.categories() {
		y := 244 + i*40
		num, pct, p := v.categoryValues(i)
		c.dot(320, y, 4, r.marker)
		c.text(rect{334, y - 16, 74, 32}, r.title, -14, body, left)
		if r.reported {
			c.box(rect{385, y - 11, 48, 22}, 6, sea)
			c.text(rect{385, y - 11, 48, 22}, "上报", 12, green, center)
		}
		c.box(rect{444, y - 4, 127, 8}, 4, pale)
		if p > 0 {
			c.box(rect{444, y - 4, max(1, int(math.Round(127*min(100, p)/100))), 8}, 4, r.marker)
		}
		c.number(rect{574, y - 16, 124, 32}, num, -15, body, right)
		c.number(rect{703, y - 16, 92, 32}, pct, -15, ink, right)
	}
	c.box(rect{315, 468, 480, 1}, 0, pale)
	note := "总占用量来自 Codex 记录。各项按内容长度估算，未归类为差额。"
	if s.Breakdown.SkillsReported {
		note = "Skills 取日志上报值。其余各项按内容长度估算，未归类为差额。"
	}
	if !v.classified() {
		note = "暂无可拆分的上下文记录。"
		if v.task.ID == "" && len(c.sessions) > 1 {
			note = "请返回概览并选择一个正在运行的会话。"
		}
	}
	c.text(rect{315, 475, 480, 31}, note, 13, subtle, left)
}
