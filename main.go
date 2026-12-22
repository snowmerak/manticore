package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/snowmerak/manticore/internal/routing"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed icon.png
var icon []byte

var version = "dev"

const appID = "com.snowmerak.manticore"
const loginFlag = "--autostart"

func launchedAtLogin(args []string) bool {
	return len(args) == 2 && args[1] == loginFlag
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == routing.HelperFlag {
		if err := routing.Helper(os.Args[2:]); err != nil {
			log.Print(err)
		}
		return
	}
	rootDir := os.UserCacheDir
	if runtime.GOOS == "linux" {
		rootDir = os.UserConfigDir
	}
	root, err := rootDir()
	if err != nil {
		log.Fatal(err)
	}
	m := &Manager{dir: filepath.Join(root, "Manticore"), nodes: make(map[string]*node)}
	var window *application.WebviewWindow
	show := func() {
		if window != nil {
			window.Show()
			window.Restore()
			window.Focus()
		}
	}
	app := application.New(application.Options{
		Name: "Manticore", Icon: icon,
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Services: []application.Service{application.NewService(m)},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: appID,
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if !launchedAtLogin(data.Args) {
					show()
				}
			},
		},
		OnShutdown: m.shutdown,
	})
	m.browse = app.Browser.OpenURL
	m.startup = app.Autostart
	if err := m.load(); err != nil {
		app.Dialog.Error().SetTitle("Manticore").SetMessage(err.Error()).Show()
		return
	}
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Hidden: launchedAtLogin(os.Args),
		Title:  "Manticore", Width: 1120, Height: 755, MinWidth: 880, MinHeight: 580, URL: "/",
	})
	tray := app.SystemTray.New()
	tray.SetIcon(icon)
	tray.SetTooltip("Manticore")
	menu := app.NewMenu()
	menu.Add("Manticore 열기").OnClick(func(*application.Context) { show() })
	menu.AddSeparator()
	menu.Add("종료").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(show)
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) { window.Hide(); e.Cancel() })
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
