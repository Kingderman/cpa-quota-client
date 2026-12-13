package quotafollow

import (
	"errors"
	"strings"
	"testing"
)

func TestHostCandidate(t *testing.T) {
	for _, tc := range []struct {
		name             string
		session, process uint32
		want             bool
	}{
		{"ChatGPT.exe", 2, 2, true},
		{"CHATgpt.EXE", 2, 2, true},
		{"ChatGPT.exe", 2, 3, false},
		{"ChatGPT.exe", 0, 0, false},
		{"ChatGPT Helper.exe", 2, 2, false},
		{"ChatGPT.exe.bak", 2, 2, false},
		{"chrome.exe", 2, 2, false},
	} {
		if got := hostCandidate(tc.session, tc.process, 10, 11, tc.name, func() bool { return true }); got != tc.want {
			t.Errorf("hostCandidate(%d, %d, %q) = %v, want %v", tc.session, tc.process, tc.name, got, tc.want)
		}
	}
	if hostCandidate(2, 2, 10, 11, "ChatGPT.exe", func() bool { return false }) {
		t.Fatal("同一会话中其他用户的同名程序不应算作宿主")
	}
	if hostCandidate(2, 2, 10, 10, "ChatGPT.exe", func() bool { return true }) {
		t.Fatal("自身不应算作宿主")
	}
}

func TestQuotedStartupCommand(t *testing.T) {
	for _, exe := range []string{
		`C:\app.exe`, `C:\有 空格\额 度.exe`, `C:\A&B (100%)\额度 🪴.EXE`,
		`\\server\my share\cpa-quota-client.exe`,
	} {
		got, err := quoteStartupPath(exe)
		if err != nil || got != `"`+exe+`" --follow-chatgpt` {
			t.Errorf("quoteStartupPath(%q) = %q, %v", exe, got, err)
		}
	}
	for _, exe := range []string{
		"", `C:\`, `C:\app.exe --extra`, `C:\bad"quote.exe`, "C:\\bad\x00.exe",
		"C:\\bad\n.exe",
	} {
		if _, err := quoteStartupPath(exe); err == nil {
			t.Errorf("accepted invalid/overlong executable: %q", exe)
		}
	}
	for _, tc := range []struct {
		extra       string
		count       int
		shouldError bool
	}{{"x", 233, false}, {"x", 234, false}, {"x", 240, true}, {"🪴", 130, true}} {
		cmd, err := quoteStartupPath(`C:\` + strings.Repeat(tc.extra, tc.count) + ".exe")
		if err != nil || (validateRunLength(cmd) != nil) != tc.shouldError {
			t.Errorf("length check for %d × %q: %v, %v", tc.count, tc.extra, err, validateRunLength(cmd))
		}
	}
}

func TestPlanLoginSettingWithoutRegistry(t *testing.T) {
	const wanted = `"D:\Tools\额度.exe" --follow-chatgpt`
	const moved = `"C:\old folder\额度.exe" --follow-chatgpt`
	for _, tc := range []struct {
		name, stored   string
		enable, exists bool
		action         runAction
		collision      bool
	}{
		{"enable absent", "", true, false, writeRunValue, false},
		{"disable absent", "", false, false, leaveRunValue, false},
		{"enable unchanged", wanted, true, true, leaveRunValue, false},
		{"unchanged path casing", `"d:\tools\额度.EXE" --follow-chatgpt`, true, true, leaveRunValue, false},
		{"argument case is significant", `"D:\Tools\额度.exe" --FOLLOW-CHATGPT`, false, true, leaveRunValue, true},
		{"disable own", wanted, false, true, removeRunValue, false},
		{"update moved copy on opt-in", moved, true, true, writeRunValue, false},
		{"remove moved copy on opt-out", moved, false, true, removeRunValue, false},
		{"do not remove foreign", `"C:\other.exe" --follow-chatgpt`, false, true, leaveRunValue, true},
		{"do not overwrite foreign", `"C:\other.exe" --follow-chatgpt`, true, true, leaveRunValue, true},
		{"do not remove unrelated args", wanted + " --unrelated", false, true, leaveRunValue, true},
		{"do not overwrite empty collision", "", true, true, leaveRunValue, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := plannedRunAction(tc.enable, tc.exists, tc.stored, wanted)
			if got != tc.action || (tc.collision && !errors.Is(err, errRunCollision)) || (!tc.collision && err != nil) {
				t.Errorf("action = %v, %v; want %v, collision: %v", got, err, tc.action, tc.collision)
			}
		})
	}
}
