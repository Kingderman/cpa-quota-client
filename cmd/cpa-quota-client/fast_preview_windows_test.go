package main

import (
	"fmt"
	"image"
	imgcolor "image/color"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 仅用于预览导出。用固定调色板保留白色文字底、抗锯齿灰阶及单蓝渐变，
// 不让每帧重新量化颜色产生闪烁或文字抖动。
type fastGIF struct {
	gif.GIF
	palette imgcolor.Palette
	cache   map[imgcolor.RGBA]uint8
}

func (g *fastGIF) addFrame(src *image.RGBA) {
	if g.cache == nil {
		g.cache = make(map[imgcolor.RGBA]uint8)
		for _, tone := range []color{white, ink, backdrop, blue, fastInk, fastBlue, fastPaper, 0xe2e7ed} {
			a := imgcolor.RGBA{uint8(tone >> 16), uint8(tone >> 8), uint8(tone), 255}
			g.palette = append(g.palette, a)
			for i := 1; i <= 16; i++ {
				mix := func(x byte) byte { return byte((int(x)*(17-i) + 255*i) / 17) }
				g.palette = append(g.palette, imgcolor.RGBA{mix(a.R), mix(a.G), mix(a.B), 255})
			}
		}
		for i := range 112 {
			tone := trackTint(white, fastBlue, float64(i)/256)
			g.palette = append(g.palette, imgcolor.RGBA{uint8(tone >> 16), uint8(tone >> 8), uint8(tone), 255})
		}
	}
	dst := image.NewPaletted(src.Rect, g.palette)
	for i := range dst.Pix {
		p := src.Pix[i*4 : i*4+4]
		c := imgcolor.RGBA{p[0], p[1], p[2], p[3]}
		index, ok := g.cache[c]
		if !ok {
			index = uint8(g.palette.Index(c))
			g.cache[c] = index
		}
		dst.Pix[i] = index
	}
	g.Image = append(g.Image, dst)
	g.Delay = append(g.Delay, 3+len(g.Image)%3/2)
}

func (g *fastGIF) save(t *testing.T, dir, name string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name+".gif"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = gif.EncodeAll(f, &g.GIF); err != nil {
		t.Fatal(err)
	}
}

// 此 Key 的最近请求为 102.4 TPS，与本机预览会话的 72.4 TPS 刻意区分。
func fastPreviewPerformance() performanceReading {
	return newPerformanceReading(&quotaclient.Performance{
		OutputTokens: new(int64(1280)), GenerationMS: new(int64(12500)), TTFTMS: new(int64(680)),
	}, nil)
}

// 三个原生控件分别绘制后合成到同一行，保留父窗口负责的两条间隙。
func fastSessionImage(t *testing.T, a *desktop) *image.RGBA {
	t.Helper()
	b := fastSessionBounds()
	row := a.newCanvas(b)
	if row == nil {
		t.Fatal("创建会话行位图失败")
	}
	defer row.close()
	row.fastBackdrop(b, overviewTrend(), false)
	frame := previewImage(row)
	for _, id := range []int{idSessionPick, idSpeed, idCache} {
		child := a.newCanvas(a.controlBounds(id))
		if child == nil {
			t.Fatal("创建会话控件失败")
		}
		child.drawControl(id, false, false)
		part := previewImage(child)
		offset := image.Pt(child.originX-row.originX, child.originY-row.originY)
		draw.Draw(frame, part.Rect.Add(offset), part, image.Point{}, draw.Src)
		child.close()
	}
	return frame
}

// CPA_FAST_PREVIEW_DIR 仅使用合成会话，按真实控件绘图路径生成三档静帧和
// 4 秒 / 30 fps 的无损帧序列、GIF，绝不访问配置、网络或用户窗口。
func TestFastPreviews(t *testing.T) {
	dir := os.Getenv("CPA_FAST_PREVIEW_DIR")
	if dir == "" {
		t.Skip("未指定 Fast 动画预览目录")
	}
	frames := filepath.Join(dir, "frames")
	if err := os.MkdirAll(frames, 0700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动 GDI+")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144} {
		a := metricPreviewDesktop(dpi)
		setAccount(a, 3680)
		now := time.Date(2026, 12, 13, 16, 20, 32, 0, time.Local)
		confirmFastTask(a, a.sessions[0], now.Add(15*time.Second))
		a.fast = fastMotion{fastTargets: a.fastSurfaces(now, true, true), running: true, seconds: .35}
		a.preview(t, dir, "fast-overview")
		a.savePreview(t, dir, "fast-hint", a.floatImage(t, a.floatReading(), true))
		if dpi == 144 {
			var card, hud fastGIF
			for i := range 120 {
				a.fast.seconds = float64(i) / 30
				img := fastSessionImage(t, a)
				savePreviewFile(t, filepath.Join(frames, fmt.Sprintf("card-%03d.png", i)), img)
				card.addFrame(img)
				dial := a.floatImage(t, a.floatReading(), false)
				savePreviewFile(t, filepath.Join(frames, fmt.Sprintf("dial-%03d.png", i)), dial)
				surface := image.NewRGBA(dial.Rect)
				draw.Draw(surface, surface.Rect, &image.Uniform{imgcolor.RGBA{226, 231, 237, 255}}, image.Point{}, draw.Src)
				draw.Draw(surface, surface.Rect, dial, image.Point{}, draw.Over)
				hud.addFrame(surface)
			}
			card.save(t, dir, "fast-card")
			hud.save(t, dir, "fast-dial")
		}
		a.fast.seconds = .35
		a.openMetric(idSpeedTab)
		a.fast.fastTargets = a.fastSurfaces(now, true, true)
		a.preview(t, dir, "fast-detail")
		a.inspect = nil
		a.sessions = exampleSessions(now, 4)
		confirmFastTask(a, a.sessions[1], now.Add(15*time.Second))
		a.fast.fastTargets = a.fastSurfaces(now, true, true)
		a.preview(t, dir, "fast-rows")
		a.hover = idSessionRow + 1
		a.preview(t, dir, "fast-rows-hover")
		a.freeFonts()
	}
}
