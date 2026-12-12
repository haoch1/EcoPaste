// EcoPaste starts one local Windows session. The per-user data directory
// does not depend on the current directory or the path chosen for upgrades.
package main

import (
	_ "embed"
	"os"
	"path/filepath"
	"slices"

	"github.com/haoch1/EcoPaste/internal/app"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/nsgo-dev/nsgo"
)

//go:embed Icon.png
var icon []byte

func dataRoot() (string, error) {
	// On Windows UserCacheDir resolves to LocalAppData.
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "EcoPaste", "2.0"), nil
}

func main() {
	release, err := native.SingleInstance()
	if err != nil {
		native.Dialog(err.Error())
		return
	}
	defer release()
	root, err := dataRoot()
	if err != nil {
		native.Dialog("无法定位 Windows 本地应用数据目录。")
		return
	}
	a, err := app.New(root, icon)
	if err != nil {
		native.Dialog("无法初始化 EcoPaste 数据目录。请检查磁盘空间和访问权限。\n\n" + err.Error())
		return
	}
	defer a.Close()
	a.Background = slices.Contains(os.Args[1:], "--background")
	nsgo.Run(a.Run, nsgo.HideDock())
}
