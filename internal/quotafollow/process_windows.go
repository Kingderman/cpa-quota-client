package quotafollow

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// https://learn.microsoft.com/windows/win32/api/wtsapi32/nf-wtsapi32-wtsenumerateprocessesexw
var enumerateProcesses = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSEnumerateProcessesExW")

// WTS_PROCESS_INFOW（信息等级 0）。只请求当前会话的进程名、PID 与用户 SID；
// 不打开任何进程或访问令牌，也不查询命令行、窗口标题和应用内容。
type wtsProcess struct {
	session, pid uint32
	name         *uint16
	owner        *windows.SID
}

// ChatGPTRunning 报告本机当前交互会话内、当前用户的 ChatGPT.exe 是否仍在运行。
// 关窗但保留后台进程不算退出。此函数不保存任何进程信息。
func ChatGPTRunning() (bool, error) {
	pid := windows.GetCurrentProcessId()
	var session uint32
	if err := windows.ProcessIdToSessionId(pid, &session); err != nil {
		return false, err
	}
	if session == 0 { // Windows 服务会话，不对应交互式桌面。
		return false, nil
	}
	if err := enumerateProcesses.Find(); err != nil {
		return false, err
	}
	var level, count uint32
	var buf *wtsProcess
	ok, _, err := enumerateProcesses.Call(
		0, uintptr(unsafe.Pointer(&level)), uintptr(session),
		uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&count)),
	)
	if ok == 0 {
		return false, err
	}
	if buf != nil {
		// 对信息等级 0 的 WTS_PROCESS_INFOW 数组可用 WTSFreeMemory。
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(buf)))
	} else if count != 0 {
		return false, errors.New("无法读取本次 Windows 会话的进程列表")
	}
	return hostInSnapshot(session, pid, unsafe.Slice(buf, count))
}

func hostInSnapshot(session, pid uint32, processes []wtsProcess) (bool, error) {
	var ownSID *windows.SID
	for _, p := range processes {
		if p.pid == pid && p.session == session {
			ownSID = p.owner
			break
		}
	}
	if ownSID == nil {
		return false, errors.New("无法确认当前 Windows 用户，已跳过本次跟随检测")
	}
	for _, p := range processes {
		if p.name != nil && hostCandidate(session, p.session, pid, p.pid, windows.UTF16PtrToString(p.name),
			func() bool { return p.owner != nil && ownSID.Equals(p.owner) }) {
			return true, nil
		}
	}
	return false, nil
}
