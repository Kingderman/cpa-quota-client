// Package quotafollow 提供 Windows 额度伴随窗的可选跟随模式。包本身不启动轮询，
// 不启动 ChatGPT，也不自动设置登录启动项。
package quotafollow

import (
	"errors"
	"strings"
	"unicode/utf16"
)

const followArgument = "--follow-chatgpt"

// 进程名并非 ChatGPT 的公开协议。只接受窄匹配，不把浏览器、网页或其他助手当成宿主。
func hostCandidate(session, processSession, self, pid uint32, name string, sameUser func() bool) bool {
	return session != 0 && session == processSession && self != pid &&
		strings.EqualFold(name, "ChatGPT.exe") && sameUser()
}

var errRunCollision = errors.New("同名登录启动项不是此额度客户端的命令，未作改动")

// 调用者另用 Windows 的 filepath.IsAbs 校验。始终引用完整路径，不经 shell；
// Windows 文件名本身不能包含双引号或控制字符。REG_SZ 不会展开 % 环境变量。
func quoteStartupPath(exe string) (string, error) {
	if !strings.HasSuffix(strings.ToLower(exe), ".exe") || strings.ContainsRune(exe, '"') ||
		strings.IndexFunc(exe, func(r rune) bool { return r < ' ' }) >= 0 {
		return "", errors.New("登录启动需要有效的 Windows 可执行文件路径")
	}
	return `"` + exe + `" ` + followArgument, nil
}

func validateRunLength(cmd string) error {
	// Run 启动项的命令行上限为 260 个 UTF-16 单元，不可静默截掉参数。
	if len(utf16.Encode([]rune(cmd))) > 260 {
		return errors.New("登录启动路径过长，请将额度客户端移至较短的路径后重试")
	}
	return nil
}

func runExecutable(cmd string) (string, bool) {
	p, ok := strings.CutSuffix(cmd, `" `+followArgument)
	if !ok || !strings.HasPrefix(p, `"`) {
		return "", false
	}
	p = p[1:]
	check, err := quoteStartupPath(p)
	return p, err == nil && check == cmd
}

func sameRunCommand(a, b string) bool {
	// 路径用 Windows 常规的大小写不敏感匹配；参数和引号格式则必须相同。
	x, okX := runExecutable(a)
	y, okY := runExecutable(b)
	return okX && okY && strings.EqualFold(x, y)
}

type runAction uint8

const (
	leaveRunValue runAction = iota
	writeRunValue
	removeRunValue
)

// 同一程序换目录后允许在用户主动勾选时更新路径。即使固定的 value 名撞车，
// 对不认识的命令也不直接覆盖或删除，只认我们的精确引号/参数格式及程序文件名。
func plannedRunAction(enable, present bool, stored, wanted string) (runAction, error) {
	unchanged := present && sameRunCommand(stored, wanted)
	if present && !unchanged {
		name := func(cmd string) string {
			p, ok := runExecutable(cmd)
			idx := strings.LastIndexAny(p, `\/`)
			if !ok || idx < 0 {
				return ""
			}
			return p[idx+1:]
		}
		if a, b := name(stored), name(wanted); a == "" || b == "" || !strings.EqualFold(a, b) {
			return leaveRunValue, errRunCollision
		}
	}
	switch {
	case enable && !unchanged:
		return writeRunValue, nil
	case !enable && present:
		return removeRunValue, nil
	default:
		return leaveRunValue, nil
	}
}
