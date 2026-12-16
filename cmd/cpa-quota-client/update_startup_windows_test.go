package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
)

func TestStartupUpdateChecksOnceAndDropsOldSource(t *testing.T) {
	previous := currentBuildVersion
	currentBuildVersion = "0.1.6"
	t.Cleanup(func() { currentBuildVersion = previous })

	a := newDesktop(96)
	a.updateSource = clientupdate.Gitee
	defer a.cancelUpdate()
	type request struct {
		ctx     context.Context
		version string
		source  clientupdate.Source
	}
	seen := make(chan request, 2)
	finish := make(chan struct{})
	a.checkRelease = func(ctx context.Context, version string, source clientupdate.Source) (*clientupdate.Release, error) {
		seen <- request{ctx, version, source}
		<-finish
		return &clientupdate.Release{Tag: "v0.1.7"}, nil
	}
	a.checkStartupUpdate()
	a.checkStartupUpdate()
	var got request
	select {
	case got = <-seen:
	case <-time.After(time.Second):
		t.Fatal("未开始启动更新检查")
	}
	if got.version != "0.1.6" || got.source != clientupdate.Gitee || a.updateBusy() {
		t.Fatalf("启动检查应使用保存的更新源，且保留手动控件，得到 %s、%s", got.version, got.source)
	}
	oldReplies := a.update.startup.replies
	a.settingsIO.saveUpdateSource = func(string) error { return nil }
	a.selectUpdateSource(idUpdateGitHub)
	if got.ctx.Err() != context.Canceled || a.update.startup.replies != nil {
		t.Fatal("切换来源应立即取消旧检查")
	}
	close(finish)
	select {
	case <-oldReplies:
	case <-time.After(time.Second):
		t.Fatal("旧检查未退出")
	}
	a.collectUpdate()
	a.checkStartupUpdate()
	if len(seen) != 0 || a.update.startup.replies != nil || a.update.startup.release != nil || a.updateBusy() {
		t.Fatal("切换来源不能接收旧结果或再次触发启动检查")
	}
}

func TestStartupUpdateHiddenAndFailedChecks(t *testing.T) {
	previous := currentBuildVersion
	currentBuildVersion = "0.1.6"
	t.Cleanup(func() { currentBuildVersion = previous })
	for _, tc := range []struct {
		name    string
		release *clientupdate.Release
		err     error
	}{
		{"新版", &clientupdate.Release{Tag: "v0.1.7"}, nil},
		{"无新版", nil, nil},
		{"离线", nil, errors.New("offline")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newDesktop(96) // 主窗尚不可见，不允许弹窗或下载。
			defer a.cancelUpdate()
			a.checkRelease = func(context.Context, string, clientupdate.Source) (*clientupdate.Release, error) {
				return tc.release, tc.err
			}
			a.checkStartupUpdate()
			deadline := time.Now().Add(time.Second)
			for a.update.startup.replies != nil && time.Now().Before(deadline) {
				a.collectUpdate()
				time.Sleep(time.Millisecond)
			}
			if a.update.startup.replies != nil || a.update.startup.release != tc.release || a.updateBusy() || a.updateText() != "" {
				t.Fatal("隐藏时只保留有新版的结果，失败或无新版应保持静默")
			}
			a.cancelUpdate()
			if a.update.startup.release != nil {
				t.Fatal("关闭应用应清除尚未展示的提醒")
			}
		})
	}
}

func TestStartupUpdateConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		accept, changeSource bool
	}{
		{"decline", false, false},
		{"accept", true, false},
		{"stale", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newDesktop(96)
			release := &clientupdate.Release{Tag: "v0.1.7"}
			a.update.startup = startupUpdate{source: a.updateSource, release: release, started: true}
			noPrompt := func(string) bool {
				t.Fatal("duplicate or premature prompt")
				return false
			}
			a.banked.confirming = true
			a.confirmStartupUpdate(noPrompt)
			a.banked.confirming, a.banked.phase = false, bankedRedeem
			a.confirmStartupUpdate(noPrompt)
			a.banked.phase, a.page, a.motionDraft = bankedIdle, settings, 1
			a.confirmStartupUpdate(noPrompt)
			a.page = overview
			calls := 0
			got := a.confirmStartupUpdate(func(tag string) bool {
				calls++
				if tag != release.Tag {
					t.Fatal("wrong version")
				}
				a.confirmStartupUpdate(noPrompt) // Windows dispatches messages during the prompt.
				if tc.changeSource {
					a.settingsIO.saveUpdateSource = func(string) error { return nil }
					a.selectUpdateSource(idUpdateGitee)
				}
				return tc.accept
			})
			a.confirmStartupUpdate(noPrompt)
			if calls != 1 || (got == release) != (tc.accept && !tc.changeSource) || a.update.startup.release != nil {
				t.Fatal("only an explicit Yes for the same source should authorize a single download")
			}
		})
	}
}
