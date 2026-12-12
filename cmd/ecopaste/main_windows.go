// EcoPaste is a portable Windows clipboard history panel.
package main

import (
	_ "embed"
	"os"
	"path/filepath"

	"github.com/haoch1/EcoPaste/internal/app"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

//go:embed Icon.png
var icon []byte

func main() {
	release, err := native.SingleInstance()
	if err != nil {
		native.Dialog(err.Error())
		return
	}
	defer release()
	path, err := os.Executable()
	if err != nil {
		native.Dialog("无法确定程序所在目录。")
		return
	}
	a, err := app.New(filepath.Dir(path), icon)
	if err != nil {
		native.Dialog("无法打开 ecopaste.db。请把 EcoPaste 放在可写的独立目录中，勿覆盖其他版本的数据库。\n\n" + err.Error())
		return
	}
	defer a.Close()
	nsgo.Run(a.Run, nsgo.HideDock(), nsgo.Appearance(core.AppearanceLight))
}
