package main

import (
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"golang.org/x/sys/windows"
)

func TestFloatPlacement(t *testing.T) {
	prev := quotaclient.FloatSettings{
		Work:   windows.Rect{Left: -1920, Top: -120, Right: 0, Bottom: 950},
		Window: windows.Rect{Left: -995, Top: 380, Right: -925, Bottom: 450},
	}
	if r := floatPlacement(prev, prev.Work, 70, 70); r != prev.Window {
		t.Fatalf("副屏上原位置未精确恢复 %+v", r)
	}
	// 原副屏移除，当前显示器使用 150% 缩放，中心仍应保持居中。
	work := windows.Rect{Top: 40, Right: 1905, Bottom: 1045}
	if r := floatPlacement(prev, work, 105, 105); r != (windows.Rect{Left: 900, Top: 490, Right: 1005, Bottom: 595}) {
		t.Fatalf("显示器变更后未按工作区重新定位 %+v", r)
	}
	prev.Window = windows.Rect{Left: -70, Top: 880, Right: 0, Bottom: 950}
	if r := floatPlacement(prev, work, 105, 105); r.Right != work.Right || r.Bottom != work.Bottom {
		t.Fatalf("缩放后应保留右下贴边 %+v", r)
	}
}
