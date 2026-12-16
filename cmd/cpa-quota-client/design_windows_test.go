package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var symbolSheet = [...]struct{ icon, caption string }{
	{"expand", "展开"}, {"compact", "小窗"}, {"float", "悬浮窗"}, {"more", "更多"}, {"left", "返回"}, {"right", "详情"}, {"down", "展开列表"}, {"up", "收起列表"}, {"link", "连接"},
	{"bolt", "速度"}, {"priorityBolt", "优先"}, {"cache", "命中"}, {"peak", "峰值"}, {"low", "谷值"}, {"layers", "上下文"}, {"refresh", "刷新"}, {"wallet", "余额"}, {"warning", "异常"},
	{"tag", "价目表"}, {"search", "搜索"}, {"star", "收藏"}, {"favorite", "已收藏"}, {"sliders", "偏好"}, {"shield", "隐私"}, {"tray", "托盘"}, {"power", "退出"}, {"collapse", "收起"},
}

func TestDesignSystem(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("图形初始化失败")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		t.Run(fmt.Sprint(dpi), func(t *testing.T) {
			a := newDesktop(dpi)
			defer a.freeFonts()
			a.page, a.inspect = overview, &metricView{tab: idSpeedTab}
			for _, start := range []int{idHome, idOrderNewest, idMotionAuto, idCloseAsk, idUpdateGitHub, idQuotaPercent, idContextTab, idRange20} {
				g := a.segments(start)
				first := a.controlBounds(start)
				if g.first != start || g.selected < start || g.selected > g.last {
					t.Fatalf("缺少默认选择 %v", g)
				}
				for id := start; id <= g.last; id++ {
					b := a.controlBounds(id)
					if b.w != first.w || b.h != controlHeight || b.x != first.x+(id-start)*first.w || b.y != first.y {
						t.Fatalf("%s 不等宽或有断缝 %v", g.name, b)
					}
					if strings.HasSuffix(a.label(id), "，已选中") != (id == g.selected) {
						t.Fatalf("选中项不一致 %d", id)
					}
					c := a.newCanvas(b)
					if c == nil {
						t.Fatal("分段控件无法绘制")
					}
					w := c.widthOf(controls[id].label, -labelSize, false)
					c.close()
					if w > b.w-8 {
						t.Errorf("%s 需要 %d，控件宽度 %d", controls[id].label, w, b.w)
					}
				}
			}
			for _, item := range symbolSheet {
				b := rect{0, 0, 28, 28}
				c := a.newCanvas(b)
				if c == nil {
					t.Fatal("图标无法绘制")
				}
				c.box(b, 0, white)
				c.icon(item.icon, 14, 14, ink)
				img := previewImage(c)
				c.close()
				pixels := 0
				for y := 0; y < img.Rect.Dy(); y++ {
					for x := 0; x < img.Rect.Dx(); x++ {
						if img.RGBAAt(x, y).R >= 250 {
							continue
						}
						if x == 0 || y == 0 || x == img.Rect.Dx()-1 || y == img.Rect.Dy()-1 {
							t.Fatalf("%s 碰到图框", item.caption)
						}
						pixels++
					}
				}
				if pixels < 8 {
					t.Fatalf("%s 图标为空", item.caption)
				}
			}
			if dir := os.Getenv("CPA_UI_PREVIEW_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				a.page, a.inspect, a.closeDraft = settings, nil, closeToTray
				a.preview(t, dir, "preferences")
				if dpi == 144 {
					a.designSheet(t, dir)
				}
			}
		})
	}
}

func (c *canvas) card(b rect) {
	c.frame(b, cardRadius, border, white)
}

func (a *desktop) designSheet(t *testing.T, dir string) {
	b := rect{0, 0, 828, 920}
	c := a.newCanvas(b)
	if c == nil {
		t.Fatal("无法绘制组件样张")
	}
	defer c.close()
	c.box(b, 0, backdrop)
	c.appMark(45, 42)
	c.text(rect{74, 20, 330, 44}, "CPA 额度助手", -20, ink, left)
	c.text(rect{520, 20, 278, 44}, "界面组件库", labelSize, body, right)
	c.card(rect{28, 80, 772, 116})
	for i, tone := range []color{ink, body, subtle, border, backdrop, blue, blueText, selectedFill, red} {
		x := 54 + 81*i
		c.box(rect{x, 102, 68, 42}, 8, tone)
		c.number(rect{x, 150, 68, 30}, fmt.Sprintf("#%06X", tone), 13, body, center)
	}
	c.card(rect{28, 212, 772, 290})
	c.text(rect{54, 224, 110, 36}, "操作", -titleSize, ink, left)
	for i, state := range []buttonState{{}, {hot: true}, {pressed: true}, {disabled: true}} {
		x := 186 + 154*i
		c.text(rect{x, 224, 126, 36}, []string{"默认", "悬停", "按下", "不可用"}[i], captionSize, body, center)
		c.button(rect{x, 270, 126, controlHeight}, white, primaryButton, state, "查询额度", "refresh")
		c.button(rect{x, 316, 126, controlHeight}, white, secondaryButton, state, "返回", "left")
	}
	c.text(rect{54, 270, 112, 36}, "主要操作", labelSize, body, left)
	c.text(rect{54, 316, 112, 36}, "次要操作", labelSize, body, left)
	c.box(rect{54, 368, 720, 1}, 0, pale)
	c.text(rect{54, 386, 112, 36}, "单选", labelSize, body, left)
	// 直接拼接客户端的原生子控件位图，不另画一套展示用滑块。
	c.finishGraphics()
	for _, pair := range [][2]int{{idCloseAsk, 186}, {idQuotaPercent, 584}} {
		g := a.segments(pair[0])
		for id := g.first; id <= g.last; id++ {
			r := a.controlBounds(id)
			child := a.newCanvas(r)
			if child == nil {
				t.Fatal("无法生成选项样张")
			}
			child.drawControl(id, false, false)
			child.finishGraphics()
			x := a.px(pair[1]) + child.originX - a.px(a.controlBounds(g.first).x)
			bitBlt.Call(c.dc, uintptr(x), uintptr(a.px(386)), uintptr(child.width), uintptr(child.height), child.dc, 0, 0, 0x00cc0020)
			child.close()
		}
	}
	c.text(rect{54, 438, 112, 36}, "状态", labelSize, body, left)
	c.toggle(rect{186, 444, 42, 24}, true, false, idRemember)
	c.toggle(rect{248, 444, 42, 24}, false, false, idFollow)
	c.checkbox(rect{326, 447, 18, 18}, true, false)
	c.checkbox(rect{364, 447, 18, 18}, false, false)
	c.badge(rect{424, 443, 80, 26}, "运行中", pale, body)
	c.badge(rect{516, 443, 80, 26}, "已锁定", selectedFill, blueText)
	c.button(rect{636, 438, 36, 36}, white, quietButton, buttonState{}, "", "float")
	c.button(rect{682, 438, 36, 36}, white, activeButton, buttonState{}, "", "float")
	c.button(rect{728, 438, 36, 36}, white, quietButton, buttonState{hot: true}, "", "more")
	c.card(rect{28, 518, 772, 262})
	c.text(rect{54, 530, 112, 36}, "图标", -titleSize, ink, left)
	for i, item := range symbolSheet {
		x, y := 88+(i%9)*81, 592+(i/9)*66
		c.icon(item.icon, x, y, ink)
		c.text(rect{x - 39, y + 12, 78, 28}, item.caption, captionSize, body, center)
	}
	c.card(rect{28, 796, 772, 96})
	c.text(rect{54, 826, 112, 36}, "额度与重置", -titleSize, ink, left)
	c.drawBalanceTrack(rect{186, 830, 174, 28}, trackState{pct: 73.6})
	c.resetTicket(rect{370, 826, 190, 36}, "3", buttonState{})
	c.resetTicket(rect{584, 826, 190, 36}, "0", buttonState{disabled: true})
	a.savePreview(t, dir, "ui-kit", previewImage(c))
}

func TestSegmentKeys(t *testing.T) {
	a := newDesktop(96)
	a.page = settings
	if !a.stepSegment(idMotionAuto, 37) || a.motionDraft != 2 || a.motionMode != 0 {
		t.Fatal("动效草稿或环绕错误")
	}
	if !a.stepSegment(idSettings, 37) || a.page != settings || a.stepSegment(idKey, 39) {
		t.Fatal("方向键丢弃了草稿或拦截了输入")
	}
	a.page = overview
	a.openMetric(idSpeedTab)
	if !a.stepSegment(idSpeedTab, 39) || a.inspect.tab != idCacheTab || !a.stepSegment(idRange60, 39) || !a.inspect.short {
		t.Fatal("指标或范围选择错误")
	}
	if a.stepSegment(idTrend, 39) || a.stepSegment(idCacheTab, 9) {
		t.Fatal("抢占了图表或 Tab 导航")
	}
}

func TestOverviewSessionScope(t *testing.T) {
	a := newDesktop(120)
	a.page, a.compact = overview, true
	a.settingsIO.saveCompact = func(bool) error { return nil }
	if a.enabled(idSessionPick) {
		t.Fatal("没有会话时不应打开空菜单")
	}
	items := exampleSessions(time.Now(), 6)
	a.setSessions(items, "运行中", nil)
	a.float.currentID, a.float.started = items[5].ID, items[5].StartedAt
	a.command(idMode, 0)
	if a.mini() || a.selectedIndex() != 5 || a.sessionPage != 1 || !a.shown(idSessionBack) {
		t.Fatal("展开时没有保留小窗中的会话及其页码")
	}
	a.command(idSessionBack, 0)
	if !a.listing() || a.sessionPage != 1 {
		t.Fatal("返回列表后未停留在原会话所在页")
	}
	a.setSessions(items[:1], "运行中", nil)
	if !a.enabled(idSessionPick) || !strings.HasPrefix(a.label(idStats), "会话详情") {
		t.Fatal("单会话菜单和详情入口不可用")
	}
}

func TestButtonTips(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("未启用原生窗口测试")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if restore := residentDesktop(t); restore != nil {
		defer restore()
	}
	a := newDesktop(96)
	a.instance, _, _ = getModuleHandle.Call(0)
	a.hwnd, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 64, 64, 0, 0, a.instance, 0)
	if a.hwnd == 0 {
		t.Fatal("无法创建隐藏测试窗口")
	}
	defer destroyWindow.Call(a.hwnd)
	a.handles[idMode], _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(wide("BUTTON"))), 0, wsChild, 0, 0, 36, 36, a.hwnd, idMode, a.instance, 0)
	for _, label := range []string{"展开详情", "切换到小窗"} {
		a.updateTip(idMode, label)
		var buf [256]uint16
		info := toolInfo{parent: a.hwnd, control: a.handles[idMode], flags: 0x11, text: &buf[0]}
		info.size = uint32(unsafe.Sizeof(info))
		sendMessage.Call(a.tips.hwnd, 0x400+56, uintptr(len(buf)), uintptr(unsafe.Pointer(&info))) // TTM_GETTEXTW
		if got := windows.UTF16ToString(buf[:]); got != label+"  (Ctrl+M)" {
			t.Fatalf("图标提示错误 %q", got)
		}
	}
}
