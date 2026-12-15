package main

// 仅主程序解析真实路径；预览、测试和无存储权限的窗口均可仅在内存中使用。
const catalogReadWarning = "无法读取价目表偏好，排序和收藏仅本次有效。"

func (a *desktop) restoreCatalogPreferences(path string) {
	prefs, err := readCatalogPreferences(path)
	if err != nil {
		// 不用默认值覆盖无法读取的文件。
		a.catalogPrefsNotice = catalogReadWarning
		return
	}
	a.catalogPrefs, a.catalogPrefsPath = prefs, path
}

func (a *desktop) saveCatalogView() {
	if a.catalogPrefsPath != "" {
		a.catalogPrefsNotice = ""
		if err := saveCatalogPreferences(a.catalogPrefsPath, a.catalogPrefs); err != nil {
			a.catalogPrefsNotice = err.Error()
		}
	}
	a.filterCatalog()
}

func (a *desktop) filterCatalog() {
	a.catalog.filterOrdered(readText(a.handles[idFilter], 256), a.catalogPrefs)
}

func isPriceStar(id int) bool    { return id >= idPriceStar && id < idPriceRow }
func isCatalogOrder(id int) bool { return id >= idOrderNewest && id <= idOrderPriceDesc }

var catalogOrders = [...]catalogOrder{orderNewest, orderPriceAsc, orderPriceDesc}

func (a *desktop) selectCatalogOrder(id int) {
	if a.segments(id).selected == id {
		return
	}
	a.slideSegment(id)
	a.catalogPrefs.Sort = catalogOrders[id-idOrderNewest]
	a.saveCatalogView()
	a.refresh()
}

func (a *desktop) toggleCatalogStar(row int) {
	p, ok := a.catalog.at(row)
	if !ok {
		return
	}
	a.catalogPrefs.toggleFavorite(p.Model)
	a.saveCatalogView()
	// 重新分页后，焦点跟随原来的模型而非原行号。键盘可直接再按一次取消。
	target := idPrices
	for i, item := range a.catalog.visible {
		if item.Model == p.Model {
			a.catalog.index = i / priceRows
			target = idPriceStar + i%priceRows
			break
		}
	}
	a.refresh()
	a.focus(target)
}

func (c *canvas) drawPriceStar(row int, b rect, hot bool) {
	p, ok := c.catalog.at(row)
	if !ok {
		return
	}
	c.box(b, 0, white)
	if hot {
		c.box(b.inset(2), 9, backdrop)
	}
	x, y := b.x+b.w/2, b.y+b.h/2
	fg, icon := disabledInk, "star"
	if hot {
		fg = ink
	}
	if c.catalogPrefs.isFavorite(p.Model) {
		fg, icon = ink, "favorite"
	}
	c.icon(icon, x, y, fg)
}
