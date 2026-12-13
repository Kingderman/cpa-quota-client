package main

import (
	"slices"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 不合并报价。服务端按模型和币种给出分档，同一模型的两种原币报价
// 可能不相邻。仅在需要时复制显示列表，模型和档位均按首次出现的顺序展示。
func groupPriceModels(rows []quotaclient.Price) []quotaclient.Price {
	first := make(map[string]int)
	split := false
	for i, p := range rows {
		if _, ok := first[p.Model]; !ok {
			first[p.Model] = i
		} else if rows[i-1].Model != p.Model {
			split = true
		}
	}
	if !split {
		return rows
	}
	display := slices.Clone(rows)
	slices.SortStableFunc(display, func(p, q quotaclient.Price) int {
		return first[p.Model] - first[q.Model]
	})
	return display
}

type modelSpan struct {
	first, last int
	mixedModes  bool
}

// 行号相对当前页。翻页后即使仍是上一页的模型，也要重新显示模型名。
func (c catalog) modelSpan(row int) modelSpan {
	p, ok := c.at(row)
	if !ok {
		return modelSpan{first: -1, last: -1}
	}
	start := c.index * priceRows
	page := c.visible[start:min(start+priceRows, len(c.visible))]
	g := modelSpan{first: row, last: row}
	for g.first > 0 && page[g.first-1].Model == p.Model {
		g.first--
	}
	for g.last+1 < len(page) && page[g.last+1].Model == p.Model {
		g.last++
	}
	for _, q := range page[g.first : g.last+1] {
		if p.ContextMode != q.ContextMode {
			g.mixedModes = true
			break
		}
	}
	return g
}
