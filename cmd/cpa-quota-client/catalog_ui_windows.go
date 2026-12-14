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

func (a *desktop) orderSelected(id int) bool {
	mode := a.catalogPrefs.Sort
	if mode == "" {
		mode = orderNewest
	}
	return mode == catalogOrders[id-idOrderNewest]
}

func (a *desktop) selectCatalogOrder(id int) {
	if a.orderSelected(id) {
		return
	}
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

// 三个选项都是独立原生按钮；相邻的按钮共同组成一个分段控件。
func (c *canvas) drawCatalogOrder(id int, b rect, hot bool) {
	first, last := controls[idOrderNewest].bounds, controls[idOrderPriceDesc].bounds
	track := rect{first.x, first.y, last.x + last.w - first.x, first.h}
	c.box(b, 0, backdrop)
	c.box(track, 10, border)
	c.box(track.inset(1), 9, white)
	fg := body
	if !c.enabled(id) {
		fg = subtle
	} else if c.orderSelected(id) {
		c.box(b.inset(3), 7, sea)
		fg = green
	} else if hot {
		c.box(b.inset(3), 7, backdrop)
	}
	if id == idOrderNewest {
		c.text(b, controls[id].label, -13, fg, center)
		return
	}
	c.text(rect{b.x + 12, b.y, 44, b.h}, "输入价", -13, fg, center)
	x, y, d := b.x+65, b.y+b.h/2, 1
	if id == idOrderPriceAsc {
		d = -1
	}
	c.shape(fg, 1.6, x, y-6*d, x, y+6*d)
	c.shape(fg, 1.6, x-4, y+2*d, x, y+6*d, x+4, y+2*d)
}

func (c *canvas) drawPriceStar(row int, b rect, hot bool) {
	p, ok := c.catalog.at(row)
	if !ok {
		return
	}
	c.box(b, 0, white)
	if hot {
		c.box(b.inset(2), 9, 0xfff4da)
	}
	x, y := b.x+b.w/2, b.y+b.h/2
	points := []int{x, y - 10, x + 3, y - 4, x + 10, y - 3, x + 5, y + 2, x + 6, y + 9, x, y + 6, x - 6, y + 9, x - 5, y + 2, x - 10, y - 3, x - 3, y - 4, x, y - 10}
	fg := color(0x81969c)
	if hot {
		fg = amber
	}
	if c.catalogPrefs.isFavorite(p.Model) {
		c.shape(0xffba32, 0, points...)
		fg = 0xbf7905
	}
	c.shape(fg, 1.5, points...)
}
