//go:build windows

package quotaclient

import (
	"bytes"
	"errors"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func localStore() (settingsStore, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil || !filepath.IsAbs(root) {
		return settingsStore{}, errSettingsRead
	}
	return settingsStore{path: filepath.Join(root, "CPAQuotaPanel", "settings.dpapi"), protect: protectData, unprotect: unprotectData, mkdir: privateDir}, nil
}

func LoadSettings() (Settings, error) {
	store, err := localStore()
	if err != nil {
		return Settings{}, err
	}
	return store.load()
}

// SaveSettings 只供用户显式保存时调用。APIKey 为空会忘记原密钥；地址也为空时删除整份设置。
func SaveSettings(s Settings) error {
	store, err := localStore()
	if err != nil {
		return errSettingsWrite
	}
	return store.save(s)
}

func privateDir(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	// 仅当前 Windows 账号及 SYSTEM，全控制并传给新文件；不依赖 os.Mkdir 的 Unix 权限位。
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	err = windows.CreateDirectory(p, &sa)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attrs&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return errSettingsWrite
	}
	return nil
}

func protectData(in []byte) ([]byte, error)   { return dpapi(in, true) }
func unprotectData(in []byte) ([]byte, error) { return dpapi(in, false) }

func dpapi(in []byte, protect bool) ([]byte, error) {
	if len(in) == 0 || len(in) > maxSettingsBlob {
		return nil, errSettingsProtect
	}
	src := windows.DataBlob{Size: uint32(len(in)), Data: unsafe.SliceData(in)}
	var out windows.DataBlob
	var err error
	if protect {
		// 不使用 LOCAL_MACHINE、不允许 UI。DPAPI 把密文与当前用户关联。
		err = windows.CryptProtectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	runtime.KeepAlive(in)
	if err != nil {
		return nil, errSettingsProtect
	}
	if out.Data == nil {
		return nil, errSettingsProtect
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	if out.Size == 0 || out.Size > maxSettingsBlob {
		return nil, errSettingsProtect
	}
	raw := unsafe.Slice(out.Data, int(out.Size))
	if !protect {
		defer clear(raw)
	}
	return bytes.Clone(raw), nil
}
