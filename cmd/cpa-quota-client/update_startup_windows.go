package main

import (
	"context"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
)

// Only the window thread owns this state. The worker writes to its own reply
// channel, so cancellation or a source change cannot deliver an old check.
type startupUpdate struct {
	started   bool
	source    clientupdate.Source
	cancel    context.CancelFunc
	replies   <-chan *clientupdate.Release
	release   *clientupdate.Release
	prompting bool
}

func (a *desktop) checkStartupUpdate() {
	s := &a.update.startup
	if s.started || a.tray.disposed {
		return
	}
	s.started = true
	source, version, check := a.updateSource, currentBuildVersion, a.checkRelease
	if _, err := clientupdate.ParseVersion(version); err != nil || source.Label() == "" || check == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	replies := make(chan *clientupdate.Release, 1)
	s.source, s.cancel, s.replies = source, cancel, replies
	hwnd := a.hwnd
	go func() {
		release, err := check(ctx, version, source)
		if err != nil || ctx.Err() != nil {
			release = nil
		}
		replies <- release
		if hwnd != 0 {
			postMessage.Call(hwnd, wmAppUpdate, 0, 0)
		}
	}()
}

func (a *desktop) cancelStartupUpdate() {
	s := &a.update.startup
	if s.cancel != nil {
		s.cancel()
	}
	s.source, s.cancel, s.replies, s.release = "", nil, nil, nil
}

func (a *desktop) collectStartupUpdate() {
	s := &a.update.startup
	if s.source != a.updateSource || a.tray.disposed {
		a.cancelStartupUpdate()
		return
	}
	select {
	case release := <-s.replies:
		s.cancel()
		s.cancel, s.replies, s.release = nil, nil, release
	default:
	}
	if s.release == nil || !a.mainVisible() {
		return
	}
	release := a.confirmStartupUpdate(a.askStartupUpdate)
	if release == nil || !a.mainVisible() {
		return
	}
	// Show download progress and errors in the same place as a tray-initiated update.
	a.changePage(settings, "")
	a.runUpdate("正在下载并校验 "+release.Tag+"…", func(ctx context.Context, report func(updateResult)) {
		stageUpdate(ctx, release, report)
	})
}

// Return a release only for a single explicit Yes on the still-current source.
// The modal message loop can process other checks, shutdown or settings changes.
func (a *desktop) confirmStartupUpdate(ask func(string) bool) *clientupdate.Release {
	s := &a.update.startup
	if s.release == nil || s.source != a.updateSource || s.prompting || !a.canOfferStartupUpdate() {
		return nil
	}
	s.prompting = true
	release := s.release
	accepted := ask(release.Tag)
	s.prompting = false
	if s.release != release || s.source != a.updateSource {
		return nil
	}
	a.cancelStartupUpdate()
	if accepted && a.canOfferStartupUpdate() {
		return release
	}
	return nil
}

func (a *desktop) canOfferStartupUpdate() bool {
	return !a.update.busy && !a.tray.disposed && !a.tray.asking && !a.tray.menu &&
		a.motion == nil && a.priceMotion == nil && !a.banked.confirming && !a.banked.writePending() && !a.updateHasUnsavedSettings()
}

func (a *desktop) askStartupUpdate(tag string) bool {
	text := wide("CPA 额度助手 " + tag + " 已发布。现在下载安装并重启吗？")
	const yesNoQuestionDefaultNo = 0x0004 | 0x0020 | 0x0100
	id, _, _ := messageBox.Call(a.hwnd, uintptr(unsafe.Pointer(text)),
		uintptr(unsafe.Pointer(wide("发现新版本"))), yesNoQuestionDefaultNo)
	return id == 6 // IDYES
}
