//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func writeUpdateFixture(t *testing.T, file, value string) {
	t.Helper()
	if value == "" {
		return
	}
	if err := os.WriteFile(file, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func verifyUpdateFixture(t *testing.T, file, want string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if want == "" && errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || string(data) != want || want == "" {
		t.Fatalf("%s: got %q (%v), expected %q or absence if empty", filepath.Base(file), data, err, want)
	}
}

// 所有文件都是临时目录中的文本，不执行原版或替换版客户端。
func TestUpdateRestoreKeepsBackup(t *testing.T) {
	const old, next, outside = "original bytes", "replacement bytes", "other application data"
	oldDigest, nextDigest := sha256.Sum256([]byte(old)), sha256.Sum256([]byte(next))
	for _, tc := range []struct {
		name, target, backup, restore, want string
		fail                                bool
	}{
		{"installed but failed health check", next, old, "", old, false},
		{"missing target", "", old, "", old, false},
		{"original never replaced", old, "", "", old, false},
		{"unknown target", outside, old, "", outside, true},
		{"modified backup", next, outside, "", next, true},
		{"missing backup", next, "", "", next, true},
		{"scratch collision", next, old, outside, next, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "含 空格")
			stage := filepath.Join(root, updateStagePrefix+"fixture")
			if err := os.MkdirAll(stage, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(root, updateAppEXE)
			backup := filepath.Join(stage, updateBackupEXE)
			restore := filepath.Join(stage, updateRestoreEXE)
			writeUpdateFixture(t, target, tc.target)
			writeUpdateFixture(t, backup, tc.backup)
			writeUpdateFixture(t, restore, tc.restore)
			if !stageBoundToTarget(stage, target) || stageBoundToTarget(stage, filepath.Join(root, "elsewhere", updateAppEXE)) {
				t.Fatal("stage must be adjacent to its own executable")
			}
			err := restoreUpdateTarget(stage, target, oldDigest, nextDigest)
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected result %v", err)
			}
			verifyUpdateFixture(t, target, tc.want)
			verifyUpdateFixture(t, backup, tc.backup)
			if tc.restore != "" {
				verifyUpdateFixture(t, restore, tc.restore)
			}
			if !tc.fail {
				// A retry after an interrupted acknowledgment is a no-op.
				if err := restoreUpdateTarget(stage, target, oldDigest, nextDigest); err != nil {
					t.Fatal(err)
				}
				verifyUpdateFixture(t, target, old)
				verifyUpdateFixture(t, backup, tc.backup)
			}
		})
	}
}

func TestUpdateLockedDestination(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, updateStagePrefix+"locked")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	target, backup := filepath.Join(root, updateAppEXE), filepath.Join(stage, updateBackupEXE)
	writeUpdateFixture(t, target, "new")
	writeUpdateFixture(t, backup, "old")
	file, err := windows.CreateFile(wide(target), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(file)
	if err := restoreUpdateTarget(stage, target, sha256.Sum256([]byte("old")), sha256.Sum256([]byte("new"))); err == nil {
		t.Fatal("a sharing violation must not be reported as a successful restore")
	}
	verifyUpdateFixture(t, target, "new")
	verifyUpdateFixture(t, backup, "old")
}

func TestUpdateCleanupAndCancellation(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, updateStagePrefix+"cancel")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	neighbor := filepath.Join(root, updateBackupEXE)
	private := filepath.Join(stage, "unrelated.txt")
	backup := filepath.Join(stage, updateBackupEXE)
	helper := filepath.Join(stage, updateHelperEXE)
	candidate := filepath.Join(stage, updateNewEXE)
	for _, path := range []string{neighbor, private, backup, helper, candidate} {
		writeUpdateFixture(t, path, "keep")
	}
	cleanupStageFiles(stage, updateHelperEXE)
	verifyUpdateFixture(t, helper, "")
	verifyUpdateFixture(t, backup, "keep")
	verifyUpdateFixture(t, candidate, "keep")
	cleanupStage(root)
	verifyUpdateFixture(t, neighbor, "keep")

	// Cancel before/after the last worker response. Neither posts to a real window.
	mailbox := &updateMailbox{}
	result := updateResult{finish: true, staged: &stagedUpdate{dir: stage}}
	mailbox.pending = []updateResult{result}
	ctx, cancel := context.WithCancel(t.Context())
	a := newDesktop(96)
	a.update = updateUI{busy: true, cancel: cancel, inbox: mailbox}
	a.cancelUpdate()
	if ctx.Err() == nil || a.update.inbox != nil || len(mailbox.take(false)) != 0 {
		t.Fatal("worker not detached")
	}
	verifyUpdateFixture(t, candidate, "")
	writeUpdateFixture(t, candidate, "late")
	mailbox.post(0, result)
	verifyUpdateFixture(t, candidate, "")
	verifyUpdateFixture(t, neighbor, "keep")
	verifyUpdateFixture(t, private, "keep")
}

// Use a copy of this test process's handle, not a PID lookup or production
// singleton. No real window, tray, follow mode, profile or network is involved.
func TestUpdateHandleHandoff(t *testing.T) {
	const marker = "update-test-child"
	if os.Getenv("CPA_TEST_HANDOFF") == marker {
		if len(os.Args) != 10 || os.Args[3] != marker {
			t.Fatal("bad test helper arguments")
		}
		parent, ready, commit, lock := parseUpdateHandle(os.Args[5]), parseUpdateHandle(os.Args[6]), parseUpdateHandle(os.Args[7]), parseUpdateHandle(os.Args[8])
		for _, h := range []windows.Handle{parent, ready, commit, lock} {
			if h == 0 {
				t.Fatal("missing inherited handle")
			}
			defer windows.CloseHandle(h)
			if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, 0); err != nil {
				t.Fatal(err)
			}
		}
		pid, err := windows.GetProcessId(parent)
		if err != nil || strconv.Itoa(int(pid)) != os.Args[9] || signaled(parent, 0) {
			t.Fatal("wrong parent process")
		}
		image, err := updateProcessImage(parent)
		self, selfErr := os.Executable()
		if err != nil || selfErr != nil || !strings.EqualFold(filepath.Clean(image), filepath.Clean(self)) {
			t.Fatal("wrong parent image")
		}
		if os.Args[4] == "early-exit" {
			return
		}
		if windows.SetEvent(ready) != nil || !signaled(commit, 10000) {
			t.Fatal("no commit")
		}
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CPA_TEST_HANDOFF", marker)
	home := t.TempDir()
	for _, key := range []string{"APPDATA", "LOCALAPPDATA", "CODEX_HOME", "USERPROFILE", "HOME", "TMP", "TEMP"} {
		t.Setenv(key, home)
	}
	for _, mode := range []string{"ready", "early-exit"} {
		t.Run(mode, func(t *testing.T) {
			parent, err := inheritableProcess(windows.CurrentProcess())
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(parent)
			ready, err := updateEvent()
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(ready)
			commit, err := updateEvent()
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(commit)
			defer windows.SetEvent(commit)
			lock, err := windows.CreateMutex(updateSA(), false, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(lock)
			child, err := startUpdateProcess(self, []string{
				"-test.run=^TestUpdateHandleHandoff$", "-test.count=1", marker, mode,
				updateArgs(parent), updateArgs(ready), updateArgs(commit), updateArgs(lock), strconv.Itoa(os.Getpid()),
			}, parent, ready, commit, lock)
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(child)
			event, err := windows.WaitForMultipleObjects([]windows.Handle{child, ready}, false, 15000)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "ready" {
				if event != windows.WAIT_OBJECT_0+1 || windows.SetEvent(commit) != nil {
					t.Fatalf("child not ready (event %d)", event)
				}
			} else if event != windows.WAIT_OBJECT_0 || signaled(ready, 0) {
				t.Fatal("early exit must not be treated as ready")
			}
			if !signaled(child, 10000) {
				t.Fatal("child did not exit")
			}
			var code uint32
			if err := windows.GetExitCodeProcess(child, &code); err != nil || code != 0 {
				t.Fatalf("subprocess failed: %d, %v", code, err)
			}
		})
	}
}
