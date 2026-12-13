package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestMetricMotionCurve(t *testing.T) {
	start := time.Unix(0, 0)
	m := metricMotion{}
	for _, closing := range []bool{false, true} {
		m.begin(start, closing)
		if m.at(start.Add(-time.Second)) != m.progress {
			t.Fatal("首帧不连续")
		}
		for i := 1; i <= 100; i++ {
			next := m.at(start.Add(m.duration * time.Duration(i) / 100))
			if next < 0 || next > 1 || closing != (next < m.progress) || next == m.progress {
				t.Fatalf("插值回退或越界: %v → %v", m.progress, next)
			}
			if i == 50 && (next == .5 || closing != (next < .5)) {
				t.Fatal("开合均应先加速后缓停")
			}
			m.progress = next
		}
		if m.at(start.Add(time.Second)) != m.progress {
			t.Fatal("延迟帧必须停在终点")
		}
	}
	m.begin(start, false)
	m.progress = m.at(start.Add(60 * time.Millisecond))
	m.begin(start.Add(60*time.Millisecond), true)
	if m.at(m.start) != m.progress || m.at(m.start.Add(m.duration)) != 0 || m.duration >= 210*time.Millisecond {
		t.Fatal("中途折返应从当前进度继续，缩短时长")
	}
}

func metricPreviewDesktop(dpi int) *desktop {
	a := newDesktop(dpi)
	a.page = overview
	now := time.Date(2026, 12, 13, 16, 20, 32, 0, time.Local)
	a.setSessions([]codexstats.Session{metricFixture(now)}, "运行中", nil)
	a.cfg = quotaclient.Settings{ServerURL: "https://cpa.example.com", APIKey: "synthetic"}
	a.reading = panelReading{rows: []quotaclient.Row{
		{Label: "5 小时剩余", Value: "73.6%"}, {Label: "本周剩余", Value: "84.9%"},
	}, updated: now}
	return a
}

// 只用合成数据和实际合成路径；不打开主窗口，不读取用户设置或采集屏幕。
func TestMetricMotionPreviews(t *testing.T) {
	dir := os.Getenv("CPA_MOTION_PREVIEW_DIR")
	if dir == "" {
		t.Skip("未指定动效预览目录")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化 GDI+")
	}
	defer stopGraphics.Call(token)
	a := metricPreviewDesktop(96)
	defer a.freeFonts()
	for i, name := range []string{"context", "speed", "cache"} {
		a.command(idStats+i, 0)
		if a.motion != nil {
			t.Fatal("离屏窗口不应自行启动定时器")
		}
		m := a.newMetricMotion(a.inspect)
		if m == nil {
			t.Fatal("无法生成预览")
		}
		for k, dirName := range []string{"open", "close"} {
			m.begin(time.Unix(0, 0), k == 1)
			for j := 0; j <= 16; j++ {
				p := m.at(m.start.Add(m.duration * time.Duration(j) / 16))
				if !m.render(p) {
					t.Fatalf("第 %d 帧合成失败", j)
				}
				img := previewImage(m.frame)
				if (p == 0 && !bytes.Equal(img.Pix, previewImage(m.home).Pix)) || (p == 1 && !bytes.Equal(img.Pix, previewImage(m.detail).Pix)) {
					t.Fatal("端点画面不一致")
				}
				savePreviewFile(t, filepath.Join(dir, fmt.Sprintf("%s-%s-%02d.png", name, dirName, j)), img)
			}
		}
		m.close()
		a.command(idMetricBack, 0)
	}
}
