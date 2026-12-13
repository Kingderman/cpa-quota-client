package quotafollow

import (
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

// 用系统的 argv 解析器回读实际 Windows 启动参数。测试不访问真实注册表。
func TestWindowsStartupCommandRoundTrip(t *testing.T) {
	for _, exe := range []string{`C:\x.exe`, `C:\有 空格 & ()\额度.exe`, `\\host\share name\x.exe`} {
		cmd, err := quoteStartupPath(exe)
		if err != nil {
			t.Fatal(err)
		}
		args, err := windows.DecomposeCommandLine(cmd)
		if err != nil || !slices.Equal(args, []string{exe, "--follow-chatgpt"}) {
			t.Fatalf("argv = %q, %v", args, err)
		}
	}
}

func TestWindowsSyntheticProcessSnapshot(t *testing.T) {
	me, err := windows.StringToSid("S-1-5-21-1-2-3-1001")
	if err != nil {
		t.Fatal(err)
	}
	other, err := windows.StringToSid("S-1-5-21-1-2-3-1002")
	if err != nil {
		t.Fatal(err)
	}
	host, _ := windows.UTF16PtrFromString("ChatGPT.exe")
	client, _ := windows.UTF16PtrFromString("cpa-quota-client.exe")
	base := []wtsProcess{
		{session: 3, pid: 42, owner: me, name: client},
		{session: 3, pid: 43, owner: other, name: host},
		{session: 4, pid: 44, owner: me, name: host},
		{session: 3, pid: 45, name: host},
	}
	if ok, err := hostInSnapshot(3, 42, base); err != nil || ok {
		t.Fatalf("matched outside own user/session: %v, %v", ok, err)
	}
	base[0].name = host // 即使将伴随程序重命名为 ChatGPT.exe，也不算宿主。
	if ok, err := hostInSnapshot(3, 42, base); err != nil || ok {
		t.Fatalf("matched self: %v, %v", ok, err)
	}
	base = append(base, wtsProcess{session: 3, pid: 47, owner: me, name: host})
	if ok, err := hostInSnapshot(3, 42, base); err != nil || !ok {
		t.Fatalf("missed matching local process: %v, %v", ok, err)
	}
	if ok, err := hostInSnapshot(3, 999, base); err == nil || ok {
		t.Fatalf("own process absent should remain unknown: %v, %v", ok, err)
	}
}
