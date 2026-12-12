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
	"github.com/nsgo-dev/nsgo/core"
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
	// NSGo claims the packaged app ID before mounting. A second launch
	// delivers OnReopen to the first process and never opens its database.
	var running *app.Application
	nsgo.Run(func(cx *core.Scope) {
		root, err := dataRoot()
		if err != nil {
			native.Dialog("无法定位 Windows 本地应用数据目录。")
			cx.Quit()
			return
		}
		running, err = app.New(root, icon)
		if err != nil {
			native.Dialog("无法初始化 EcoPaste 数据目录。请检查磁盘空间和访问权限。\n\n" + err.Error())
			cx.Quit()
			return
		}
		running.Background = slices.Contains(os.Args[1:], "--background")
		running.Run(cx)
	}, nsgo.HideDock())
	if running != nil {
		running.Close()
	}
}
