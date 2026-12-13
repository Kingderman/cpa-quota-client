package main

import (
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"golang.org/x/sys/windows"
)

// restoreFloat 仅在主程序启动时调用，普通窗口测试与预览不读取真实偏好。
func (a *desktop) restoreFloat() {
	a.restoreFloatState(quotaclient.LoadFloatSettings(), quotaclient.SaveFloatSettings)
}

func (a *desktop) restoreFloatState(s quotaclient.FloatSettings, save func(quotaclient.FloatSettings) error) {
	a.float.saved, a.float.persist = s, nil
	// 自动恢复不重写偏好，避免临时断开的副屏导致原位置丢失。
	if s.Visible && !a.showFloat() {
		a.note("暂时无法恢复悬浮窗，请手动重新打开。")
	}
	a.float.persist = save
	a.updateControl(idFloat)
}

func (a *desktop) rememberFloat() {
	f := &a.float
	if f.persist == nil || f.hwnd == 0 || a.tray.disposed {
		return
	}
	s := f.saved
	var r windows.Rect
	monitor, _, _ := monitorFromWindow.Call(f.hwnd, 2)
	work, ok := floatWork(monitor)
	if got, _, _ := floatBounds.Call(f.hwnd, uintptr(unsafe.Pointer(&r))); got != 0 && ok {
		s.Window, s.Work = floatClamp(r, work), work
	}
	s.Visible = f.shown
	if s == f.saved {
		return
	}
	if err := f.persist(s); err != nil {
		a.note(err.Error())
		return
	}
	f.saved = s
}

// 工作区、缩放不变时精确还原。尺寸变化时按可移动范围的原比例摆放，
// 贴边的小窗会继续贴边，不会遮住任务栏。先扩大至 int64 再做乘法。
func floatPlacement(s quotaclient.FloatSettings, work windows.Rect, width, height int32) windows.Rect {
	axis := func(pos, oldMin, oldMax, oldSize, start, end, size int32) int32 {
		oldSpan := int64(oldMax) - int64(oldMin) - int64(oldSize)
		span := int64(end) - int64(start) - int64(size)
		if oldSpan <= 0 || span <= 0 {
			return start
		}
		offset := (int64(pos)-int64(oldMin))*span + oldSpan/2
		return int32(int64(start) + offset/oldSpan)
	}
	r, w := s.Window, s.Work
	x := axis(r.Left, w.Left, w.Right, r.Right-r.Left, work.Left, work.Right, width)
	y := axis(r.Top, w.Top, w.Bottom, r.Bottom-r.Top, work.Top, work.Bottom, height)
	return floatClamp(windows.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, work)
}
