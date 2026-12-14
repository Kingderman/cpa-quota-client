package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
	"golang.org/x/sys/windows"
)

const (
	updateAppEXE      = "cpa-quota-client.exe"
	updateHelperEXE   = "apply-update.exe"
	updateNewEXE      = "replacement.exe"
	updateBackupEXE   = "previous.exe"
	updateRestoreEXE  = "restore.exe"
	updateStagePrefix = ".cpa-quota-update-"
	updateMutexName   = `Local\CPAQuotaClient.Update.v1`
	updateInitWait    = 8000
	updateExitWait    = 30000
	updateLaunchWait  = 25000
	updateFileLimit   = 64 << 20
)

func updateInProgress() bool {
	lock, err := windows.OpenMutex(windows.SYNCHRONIZE, false, wide(updateMutexName))
	if err == nil {
		windows.CloseHandle(lock)
	}
	return !errors.Is(err, windows.ERROR_FILE_NOT_FOUND)
}

func checkUpdateTarget(target string) error {
	if windows.GetCurrentProcessToken().IsElevated() {
		return errElevatedUpdate
	}
	if !strings.EqualFold(filepath.Base(target), updateAppEXE) || !filepath.IsAbs(target) {
		return errors.New("unexpected executable name")
	}
	volume := filepath.VolumeName(target)
	if len(volume) != 2 || windows.GetDriveType(wide(volume+"\\")) != windows.DRIVE_FIXED {
		return errors.New("update needs a local fixed disk")
	}
	if err := rejectReparse(target); err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("not a regular executable")
	}
	return nil
}

// Refuse links and junctions along the complete path, including the file itself.
func rejectReparse(path string) error {
	for clean := filepath.Clean(path); ; {
		attr, err := windows.GetFileAttributes(wide(clean))
		if err != nil {
			return err
		}
		if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return errors.New("update path uses a reparse point")
		}
		parent := filepath.Dir(clean)
		if parent == clean {
			return nil
		}
		clean = parent
	}
}

func stageBoundToTarget(dir, target string) bool {
	return strings.HasPrefix(filepath.Base(dir), updateStagePrefix) &&
		strings.EqualFold(filepath.Dir(dir), filepath.Dir(target)) && rejectReparse(dir) == nil
}

func cleanupStage(dir string) {
	cleanupStageFiles(dir, updateNewEXE, updateBackupEXE, updateRestoreEXE, updateHelperEXE)
}

func cleanupStageFiles(dir string, names ...string) {
	if !strings.HasPrefix(filepath.Base(dir), updateStagePrefix) || rejectReparse(dir) != nil {
		return
	}
	// Never recursively remove files, and never touch settings or user data.
	for _, name := range names {
		path := filepath.Join(dir, name)
		if rejectReparse(path) == nil {
			_ = os.Remove(path)
		}
	}
	_ = os.Remove(dir)
}

func hashUpdateFile(path string, into io.Writer) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	if err := rejectReparse(path); err != nil {
		return digest, err
	}
	f, err := os.Open(path)
	if err != nil {
		return digest, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > updateFileLimit {
		return digest, errors.New("invalid executable size")
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(h, into), io.LimitReader(f, updateFileLimit+1))
	if err != nil || n != info.Size() {
		return digest, errors.New("could not read complete executable")
	}
	copy(digest[:], h.Sum(nil))
	return digest, nil
}

func copyUpdateFile(source, dest string) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return digest, err
	}
	digest, err = hashUpdateFile(source, f)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(dest)
	}
	return digest, err
}

func updateArgs(h windows.Handle) string { return strconv.FormatUint(uint64(h), 10) }

func parseUpdateHandle(s string) windows.Handle {
	n, err := strconv.ParseUint(s, 10, strconv.IntSize)
	if err != nil {
		return 0
	}
	return windows.Handle(n)
}

func updateSA() *windows.SecurityAttributes {
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
}

func updateEvent() (windows.Handle, error) { return windows.CreateEvent(updateSA(), 1, 0, nil) }

func signaled(handle windows.Handle, ms uint32) bool {
	status, err := windows.WaitForSingleObject(handle, ms)
	return err == nil && status == windows.WAIT_OBJECT_0
}

func inheritableProcess(process windows.Handle) (windows.Handle, error) {
	var result windows.Handle
	self := windows.CurrentProcess()
	err := windows.DuplicateHandle(self, process, self, &result, windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, true, 0)
	return result, err
}

func startUpdateProcess(exe string, args []string, handles ...windows.Handle) (windows.Handle, error) {
	s := &syscall.SysProcAttr{}
	for _, h := range handles {
		s.AdditionalInheritedHandles = append(s.AdditionalInheritedHandles, syscall.Handle(h))
	}
	// Keep the actual returned process handle. Reopening by PID could select
	// a different process if the child exited before the lookup.
	_, h, err := syscall.StartProcess(exe, append([]string{exe}, args...), &syscall.ProcAttr{
		Dir: filepath.Dir(exe), Env: os.Environ(), Files: []uintptr{0, 0, 0}, Sys: s,
	})
	return windows.Handle(h), err
}

func launchUpdateHelper(stage stagedUpdate, follow bool) error {
	target, err := os.Executable()
	if err != nil || checkUpdateTarget(target) != nil || !stageBoundToTarget(stage.dir, target) {
		return errors.New("invalid update path")
	}
	lock, err := windows.CreateMutex(updateSA(), false, wide(updateMutexName))
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if err != nil {
		return err
	}
	helper := filepath.Join(stage.dir, updateHelperEXE)
	if _, err = copyUpdateFile(target, helper); err != nil {
		return err
	}
	old, err := inheritableProcess(windows.CurrentProcess())
	if err != nil {
		return err
	}
	defer windows.CloseHandle(old)
	ready, err := updateEvent()
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ready)
	commit, err := updateEvent()
	if err != nil {
		return err
	}
	defer windows.CloseHandle(commit)
	child, err := startUpdateProcess(helper, []string{"--apply-staged-update", updateArgs(old), updateArgs(ready), updateArgs(commit),
		updateArgs(lock), strconv.FormatBool(follow), hex.EncodeToString(stage.digest[:]), stage.tag}, old, ready, commit, lock)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(child)
	event, err := windows.WaitForMultipleObjects([]windows.Handle{child, ready}, false, updateInitWait)
	if err != nil || event != windows.WAIT_OBJECT_0+1 || windows.SetEvent(commit) != nil {
		_ = windows.TerminateProcess(child, 1)
		_ = signaled(child, 5000)
		return errors.New("updater not ready")
	}
	// No further work in this process; its window loop exits through WM_DESTROY.
	return nil
}

func updateProcessImage(h windows.Handle) (string, error) {
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

func runUpdateHelper(args []string) {
	if len(args) != 7 {
		return
	}
	parent, ready, commit, lock := parseUpdateHandle(args[0]), parseUpdateHandle(args[1]), parseUpdateHandle(args[2]), parseUpdateHandle(args[3])
	if parent == 0 || ready == 0 || commit == 0 || lock == 0 {
		return
	}
	defer windows.CloseHandle(parent)
	defer windows.CloseHandle(ready)
	defer windows.CloseHandle(commit)
	defer windows.CloseHandle(lock)
	follow, err := strconv.ParseBool(args[4])
	nextDigest, decodeErr := hex.DecodeString(args[5])
	if err != nil || decodeErr != nil || len(nextDigest) != sha256.Size {
		return
	}
	version, err := clientupdate.ParseVersion(args[6])
	current, currentErr := clientupdate.ParseVersion(currentBuildVersion)
	if err != nil || currentErr != nil || version.Compare(current) <= 0 {
		return
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), updateHelperEXE) {
		return
	}
	stage := filepath.Dir(exe)
	target := filepath.Join(filepath.Dir(stage), updateAppEXE)
	oldExe, err := updateProcessImage(parent)
	if err != nil || !stageBoundToTarget(stage, target) || checkUpdateTarget(target) != nil ||
		!strings.EqualFold(filepath.Clean(oldExe), target) {
		return
	}
	oldDigest, err := hashUpdateFile(target, io.Discard)
	helperDigest, helperErr := hashUpdateFile(exe, io.Discard)
	newExe := filepath.Join(stage, updateNewEXE)
	newDigest, newErr := hashUpdateFile(newExe, io.Discard)
	if err != nil || helperErr != nil || newErr != nil || oldDigest != helperDigest ||
		newDigest != [sha256.Size]byte(nextDigest) || validateUpdateVersion(newExe, args[6]) != nil {
		return
	}
	if windows.SetEvent(ready) != nil || !signaled(commit, updateInitWait) {
		return
	}
	if !signaled(parent, updateExitWait) {
		cleanupStageFiles(stage, updateNewEXE)
		popup("旧版仍在运行，未安装更新。")
		return
	}
	backup := filepath.Join(stage, updateBackupEXE)
	backupDigest, err := copyUpdateFile(target, backup)
	if err != nil || backupDigest != oldDigest {
		// The program wasn't replaced; relaunch only the known original.
		if h, hashErr := hashUpdateFile(target, io.Discard); hashErr == nil && h == oldDigest {
			if _, startErr := startUpdatedClient(target, follow, true, currentBuildVersion); startErr == nil {
				cleanupStageFiles(stage, updateNewEXE, updateBackupEXE)
				return
			}
		}
		popup("未替换旧版。请双击 cpa-quota-client.exe 重新打开。")
		return
	}
	// The download and the live executable must still be the exact pair we
	// backed up and verified, rather than another file placed at either path.
	liveDigest, liveErr := hashUpdateFile(target, io.Discard)
	candidate, nextErr := hashUpdateFile(newExe, io.Discard)
	replaced := liveErr == nil && liveDigest == oldDigest && nextErr == nil && candidate == newDigest &&
		moveUpdateFile(newExe, target) == nil
	if replaced {
		if h, err := hashUpdateFile(target, io.Discard); err == nil && h == newDigest {
			safe, err := startUpdatedClient(target, follow, false, args[6])
			if err == nil {
				cleanupStageFiles(stage, updateNewEXE, updateBackupEXE)
				return
			}
			if !safe {
				showUpdateBackup(backup, oldDigest)
				return
			}
		}
	}
	if err := restoreUpdateTarget(stage, target, oldDigest, newDigest); err != nil {
		showUpdateBackup(backup, oldDigest)
		return
	}
	if _, err := startUpdatedClient(target, follow, true, currentBuildVersion); err != nil {
		popup("已恢复旧版文件。请双击 cpa-quota-client.exe 重新打开。")
	} else {
		cleanupStageFiles(stage, updateNewEXE, updateBackupEXE, updateRestoreEXE)
	}
}

func restoreUpdateTarget(stage, target string, oldDigest, newDigest [sha256.Size]byte) error {
	// A failed move is not proof that the destination is untouched. Only
	// replace our known candidate or a missing target; spare external edits.
	current, err := hashUpdateFile(target, io.Discard)
	switch planUpdateRecovery(current, err, oldDigest, newDigest) {
	case keepUpdateTarget:
		return nil
	case refuseUpdateRecovery:
		return errors.New("update target changed unexpectedly")
	}
	backup := filepath.Join(stage, updateBackupEXE)
	restore := filepath.Join(stage, updateRestoreEXE)
	digest, err := copyUpdateFile(backup, restore)
	if err != nil || digest != oldDigest {
		return errors.New("invalid update backup")
	}
	digest, err = hashUpdateFile(restore, io.Discard)
	if err != nil || digest != oldDigest {
		return errors.New("invalid restoration copy")
	}
	current, err = hashUpdateFile(target, io.Discard)
	switch planUpdateRecovery(current, err, oldDigest, newDigest) {
	case keepUpdateTarget:
		return nil
	case refuseUpdateRecovery:
		return errors.New("update target changed during the backup copy")
	}
	if err := moveUpdateFile(restore, target); err != nil {
		return err
	}
	digest, err = hashUpdateFile(target, io.Discard)
	if err != nil || digest != oldDigest {
		return errors.New("restored executable could not be verified")
	}
	// Do not consume the backup until the restored process reports ready.
	return nil
}

func showUpdateBackup(backup string, oldDigest [sha256.Size]byte) {
	if digest, err := hashUpdateFile(backup, io.Discard); err == nil && digest == oldDigest {
		popup("无法自动恢复。请退出额度助手，将以下备份复制回程序目录，并改名为 cpa-quota-client.exe：\n" + backup)
	} else {
		popup("无法验证旧版备份。请勿运行暂存文件，请从 GitHub 或 Gitee 的正式发行版手动下载。\n" + clientupdate.ReleasePage + "\n" + clientupdate.GiteeReleasePage)
	}
}

func moveUpdateFile(source, dest string) error {
	if err := rejectReparse(source); err != nil {
		return err
	}
	if err := rejectReparse(filepath.Dir(dest)); err != nil {
		return err
	}
	if err := rejectReparse(dest); err != nil && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return err
	}
	return windows.MoveFileEx(wide(source), wide(dest), windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

// The boolean says whether the launched child has exited, and rollback is safe.
func startUpdatedClient(target string, follow, restored bool, expectedVersion string) (bool, error) {
	ready, err := updateEvent()
	if err != nil {
		return true, err
	}
	defer windows.CloseHandle(ready)
	helper, err := inheritableProcess(windows.CurrentProcess())
	if err != nil {
		return true, err
	}
	defer windows.CloseHandle(helper)
	child, err := startUpdateProcess(target, []string{"--update-restarted", updateArgs(ready), updateArgs(helper),
		strconv.FormatBool(follow), strconv.FormatBool(restored), expectedVersion}, ready, helper)
	if err != nil {
		return true, err
	}
	defer windows.CloseHandle(child)
	// Child first: a program that has already died is not an accepted update.
	event, err := windows.WaitForMultipleObjects([]windows.Handle{child, ready}, false, updateLaunchWait)
	if err == nil && event == windows.WAIT_OBJECT_0+1 {
		return false, nil
	}
	_ = windows.TerminateProcess(child, 1)
	if !signaled(child, 5000) {
		return false, errors.New("updated process did not stop")
	}
	return true, errors.New("updated process did not report ready")
}

type updateRestart struct {
	ready, helper    windows.Handle
	follow, restored bool
	stage            string
}

func parseUpdateRestart(args []string) *updateRestart {
	if len(args) != 6 || args[0] != "--update-restarted" {
		return nil
	}
	ready, helper := parseUpdateHandle(args[1]), parseUpdateHandle(args[2])
	follow, err := strconv.ParseBool(args[3])
	restored, restoredErr := strconv.ParseBool(args[4])
	version, versionErr := clientupdate.ParseVersion(args[5])
	current, currentErr := clientupdate.ParseVersion(currentBuildVersion)
	if ready == 0 || helper == 0 || err != nil || restoredErr != nil ||
		versionErr != nil || currentErr != nil || version.Compare(current) != 0 {
		return nil
	}
	helperExe, err := updateProcessImage(helper)
	target, targetErr := os.Executable()
	if err != nil || targetErr != nil || !strings.EqualFold(filepath.Base(helperExe), updateHelperEXE) ||
		!stageBoundToTarget(filepath.Dir(helperExe), target) || checkUpdateTarget(target) != nil || !updateInProgress() {
		return nil
	}
	return &updateRestart{ready: ready, helper: helper, follow: follow, restored: restored, stage: filepath.Dir(helperExe)}
}

func (r *updateRestart) cleanAfterHelperExit() {
	var handle windows.Handle
	self := windows.CurrentProcess()
	if windows.DuplicateHandle(self, r.helper, self, &handle, windows.SYNCHRONIZE, false, 0) != nil {
		return
	}
	go func() {
		defer windows.CloseHandle(handle)
		if signaled(handle, 2*updateLaunchWait) {
			// Only the helper removes the backup after a successful handshake.
			cleanupStageFiles(r.stage, updateHelperEXE)
		}
	}()
}

func validateUpdateVersion(path, tag string) error {
	want, err := clientupdate.ParseVersion(tag)
	if err != nil {
		return err
	}
	var unused windows.Handle
	size, err := windows.GetFileVersionInfoSize(path, &unused)
	if err != nil || size == 0 || size > 1<<20 {
		return errors.New("missing Windows version information")
	}
	data := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&data[0])); err != nil {
		return err
	}
	var fixed *windows.VS_FIXEDFILEINFO
	var count uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&data[0]), "\\", unsafe.Pointer(&fixed), &count); err != nil ||
		fixed == nil || uintptr(count) < unsafe.Sizeof(*fixed) || fixed.Signature != 0xfeef04bd {
		return errors.New("invalid Windows version information")
	}
	for _, pair := range [][2]uint32{
		{fixed.FileVersionMS, fixed.FileVersionLS},
		{fixed.ProductVersionMS, fixed.ProductVersionLS},
	} {
		v, err := clientupdate.ParseVersion(fmt.Sprintf("%d.%d.%d.%d", pair[0]>>16, pair[0]&0xffff, pair[1]>>16, pair[1]&0xffff))
		if err != nil || v.Compare(want) != 0 {
			return errors.New("Windows version does not match the release tag")
		}
	}
	return nil
}
