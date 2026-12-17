package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
)

// Release packaging sets the same version here and in the Windows resource.
var currentBuildVersion = "dev"
var errElevatedUpdate = errors.New("update requires a non-elevated process")

type updateResult struct {
	text   string
	finish bool
	failed bool
	staged *stagedUpdate
}

type updateUI struct {
	busy    bool
	text    string
	failed  bool
	cancel  context.CancelFunc
	inbox   *updateMailbox
	startup startupUpdate
}

type updateMailbox struct {
	mu      sync.Mutex
	closed  bool
	pending []updateResult
}

func (m *updateMailbox) post(hwnd uintptr, r updateResult) {
	m.mu.Lock()
	open := !m.closed
	if open {
		m.pending = append(m.pending, r)
	}
	m.mu.Unlock()
	if open {
		postMessage.Call(hwnd, wmAppUpdate, 0, 0)
	} else if r.staged != nil {
		cleanupStage(r.staged.dir)
	}
}

func (m *updateMailbox) take(closeBox bool) []updateResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = m.closed || closeBox
	results := m.pending
	m.pending = nil
	return results
}

func (a *desktop) updateBusy() bool   { return a.update.busy }
func (a *desktop) updateText() string { return a.update.text }

func (a *desktop) updateHasUnsavedSettings() bool {
	if a.page != settings {
		return false
	}
	return strings.TrimSpace(readText(a.handles[idURL], maxURL)) != a.cfg.ServerURL ||
		strings.TrimSpace(readText(a.handles[idKey], maxKey)) != a.cfg.APIKey ||
		a.checks[0] != a.remembered || a.checks[1] != a.following ||
		(a.startupKnown && a.checks[2] != a.startupBefore) ||
		a.closeDraft != a.tray.defaultClose || a.motionDraft != a.motionMode
}

func (a *desktop) startUpdate() {
	if a.update.busy || a.tray.disposed || a.tray.asking || a.update.startup.prompting {
		return
	}
	source, version, check := a.updateSource, currentBuildVersion, a.checkRelease
	if source.Label() == "" {
		a.update.text, a.update.failed = "请重新选择更新源。", true
		a.refresh()
		return
	}
	if _, err := clientupdate.ParseVersion(version); err != nil {
		a.update.text, a.update.failed = "开发版不支持自动更新。", false
		a.refresh()
		return
	}
	if a.updateHasUnsavedSettings() {
		a.update.text, a.update.failed = "请先保存设置，然后检查更新。", false
		a.refresh()
		return
	}
	a.cancelStartupUpdate()
	a.runUpdate("正在检查 "+source.Label()+" 更新…", func(ctx context.Context, report func(updateResult)) {
		release, err := check(ctx, version, source)
		switch {
		case err != nil:
			report(updateResult{text: userUpdateError(err, "检查更新失败，请稍后重试。"), finish: true, failed: true})
		case release == nil:
			report(updateResult{text: "当前已是最新版。", finish: true})
		default:
			stageUpdate(ctx, release, report)
		}
	})
}

func (a *desktop) runUpdate(text string, work func(context.Context, func(updateResult))) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	inbox := &updateMailbox{}
	a.update.failed = false
	a.update.busy, a.update.text, a.update.cancel, a.update.inbox = true, text, cancel, inbox
	a.refresh()
	hwnd := a.hwnd
	go work(ctx, func(r updateResult) { inbox.post(hwnd, r) })
}

func stageUpdate(ctx context.Context, release *clientupdate.Release, report func(updateResult)) {
	fail := func(text string) { report(updateResult{text: text, finish: true, failed: true}) }
	report(updateResult{text: "正在下载并校验 " + release.Tag + "…"})
	stage, err := createUpdateStage()
	if err != nil {
		if errors.Is(err, errElevatedUpdate) {
			fail("请以普通用户身份运行后再更新。")
		} else {
			fail("无法写入程序目录，请手动更新。")
		}
		return
	}
	stage.tag = release.Tag
	stage.digest, err = clientupdate.Download(ctx, release, filepath.Join(stage.dir, updateNewEXE))
	if err == nil {
		err = validateUpdateVersion(filepath.Join(stage.dir, updateNewEXE), stage.tag)
	}
	if err != nil {
		cleanupStage(stage.dir)
		fail(userUpdateError(err, "下载或校验失败，旧版未修改。"))
		return
	}
	if ctx.Err() != nil {
		cleanupStage(stage.dir)
		fail("更新超时，旧版未修改。")
		return
	}
	report(updateResult{text: "即将重启并安装 " + release.Tag + "…", finish: true, staged: stage})
}

func userUpdateError(err error, fallback string) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "连接更新源超时，请稍后重试。"
	}
	if errors.Is(err, clientupdate.ErrRateLimited) {
		return "更新请求过于频繁，请稍后重试。"
	}
	// Never display raw URLs/HTTP responses or log connection details.
	// Package-specific failures are intentionally collapsed to a safe message.
	return fallback
}

func (a *desktop) collectUpdate() {
	a.collectStartupUpdate()
	if a.update.inbox == nil || a.tray.disposed {
		return
	}
	for _, r := range a.update.inbox.take(false) {
		a.update.text, a.update.failed = r.text, r.failed
		if r.finish {
			a.update.busy = false
			a.update.cancel()
			a.update.cancel, a.update.inbox = nil, nil
		}
		a.refresh()
		if r.staged == nil {
			if r.finish {
				return
			}
			continue
		}
		if a.tray.asking || a.banked.confirming || a.banked.writePending() || a.updateHasUnsavedSettings() {
			cleanupStage(r.staged.dir)
			a.update.text, a.update.failed = "请先完成当前操作，再检查更新。", false
			a.refresh()
			return
		}
		if err := launchUpdateHelper(*r.staged, a.following); err != nil {
			cleanupStage(r.staged.dir)
			a.update.text, a.update.failed = "无法启动更新，旧版未修改。", true
			a.refresh()
			return
		}
		// Same direct-exit path as the tray; do not ask to hide in the tray.
		destroyWindow.Call(a.hwnd)
		return
	}
}

func (a *desktop) cancelUpdate() {
	a.cancelStartupUpdate()
	if a.update.cancel == nil {
		return
	}
	a.update.cancel()
	for _, r := range a.update.inbox.take(true) {
		if r.staged != nil {
			cleanupStage(r.staged.dir)
		}
	}
	a.update.cancel, a.update.inbox = nil, nil
}

type stagedUpdate struct {
	dir    string
	tag    string
	digest [sha256.Size]byte
}

func createUpdateStage() (*stagedUpdate, error) {
	target, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if err := checkUpdateTarget(target); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), updateStagePrefix)
	if err != nil {
		return nil, err
	}
	return &stagedUpdate{dir: dir}, nil
}
