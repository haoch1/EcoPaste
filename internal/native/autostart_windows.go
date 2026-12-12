package native

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKey  = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"
	runName = "EcoPaste"
)

func autoStartCommand(path string) (string, error) {
	cmd := "\"" + path + "\" --background"
	// Run values are limited to 260 UTF-16 code units.
	wide, err := windows.UTF16FromString(cmd)
	if err != nil || len(wide)-1 > 260 {
		return "", errors.New("程序路径过长，无法设置开机启动")
	}
	return cmd, nil
}

// Never replace or remove another installation's entry, even when the
// registry value has the same name. Keep AutoStart strictly read-only.
func ownsRunValue(command, current string, typ uint32, err error) (bool, error) {
	switch {
	case errors.Is(err, registry.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case typ != registry.SZ || !strings.EqualFold(current, command):
		return false, errors.New("同名开机启动项已被其他程序占用")
	}
	return true, nil
}

func readRunValue(key registry.Key) (string, bool, error) {
	path, err := os.Executable()
	if err != nil {
		return "", false, err
	}
	cmd, err := autoStartCommand(path)
	if err != nil {
		return "", false, err
	}
	current, typ, err := key.GetStringValue(runName)
	owned, err := ownsRunValue(cmd, current, typ, err)
	return cmd, owned, err
}

func AutoStart() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	_, owned, _ := readRunValue(key)
	return owned
}

func SetAutoStart(on bool) error {
	const access = registry.QUERY_VALUE | registry.SET_VALUE
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, access)
	if errors.Is(err, registry.ErrNotExist) {
		if !on {
			return nil
		}
		key, _, err = registry.CreateKey(registry.CURRENT_USER, runKey, access)
	}
	if err != nil {
		return err
	}
	defer key.Close()
	cmd, owned, err := readRunValue(key)
	if err != nil || owned == on {
		return err
	}
	if on {
		return key.SetStringValue(runName, cmd)
	}
	return key.DeleteValue(runName)
}
