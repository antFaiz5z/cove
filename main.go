package main

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"runtime"

	"cove/internal/agent"
	"cove/internal/config"
	"cove/internal/i18n"
	"cove/internal/remote"
	coveui "cove/internal/ui"
	"cove/internal/updater"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// version is overridden at release build time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

//go:embed assets/icon.png
var appIconPNG []byte

func buildMenu(app *coveui.App, locale string) *mygo.Menu {
	t := func(k string) string { return i18n.T(locale, k) }
	langItems := []*mygo.MenuItem{
		{
			Label: t("app.menu.langSystem"),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if app.Win != nil {
					app.Win.Update(func() {
						app.SetLocale("")
						app.SavePreferences()
						app.Sync()
					})
				} else {
					app.SetLocale("")
				}
			},
		},
		mygo.Separator(),
	}
	for _, loc := range i18n.AllLocales() {
		tag := loc.Tag
		langItems = append(langItems, &mygo.MenuItem{
			Label: loc.NativeName,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if app.Win != nil {
					app.Win.Update(func() {
						app.SetLocale(tag)
						app.SavePreferences()
						app.Sync()
					})
				} else {
					app.SetLocale(tag)
				}
			},
		})
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleEditMenu},
		{Label: t("app.menu.workspace"), Submenu: []*mygo.MenuItem{
			{
				Label:       t("app.menu.newTab"),
				Accelerator: "CmdOrCtrl+T",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.NewTab()
							app.Sync()
						})
					}
				},
			},
			{
				Label:       t("app.menu.toggleSplit"),
				Accelerator: "CmdOrCtrl+\\",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.ToggleSplit()
							app.Sync()
						})
					}
				},
			},
			{
				Label:       t("app.menu.toggleSidebar"),
				Accelerator: "CmdOrCtrl+B",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.ToggleSidebar()
							app.Sync()
						})
					}
				},
			},
			{
				Label:       t("app.menu.toggleDiff"),
				Accelerator: "CmdOrCtrl+D",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.ToggleDiff()
							app.Sync()
						})
					}
				},
			},
			mygo.Separator(),
			{
				Label:       t("app.menu.fontSizeIncrease"),
				Accelerator: "CmdOrCtrl+=",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.AdjustFontSize(1)
							app.Sync()
						})
					}
				},
			},
			{
				Label:       t("app.menu.fontSizeDecrease"),
				Accelerator: "CmdOrCtrl+-",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.AdjustFontSize(-1)
							app.Sync()
						})
					}
				},
			},
			{
				Label:       t("app.menu.fontSizeReset"),
				Accelerator: "CmdOrCtrl+0",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.ResetFontSize()
							app.Sync()
						})
					}
				},
			},
			mygo.Separator(),
			{Label: t("app.menu.language"), Submenu: langItems},
			{
				Label: t("app.menu.checkUpdates"),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.CheckForUpdates(true)
							app.Sync()
						})
					}
				},
			},
			{
				Label: t("app.menu.checkAgentUpdates"),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.OpenAgentSettingsAndCheckUpdates()
							app.Sync()
						})
					}
				},
			},
			{
				Label:       t("app.menu.settings"),
				Accelerator: "CmdOrCtrl+,",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.OpenSettings()
							app.Sync()
						})
					}
				},
			},
			{
				Label: t("app.menu.setupGuide"),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if app.Win != nil {
						app.Win.Update(func() {
							app.OpenOnboarding()
							app.Sync()
						})
					}
				},
			},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-version", "-v":
			fmt.Printf("cove %s\n", version)
			return
		case "serve":
			if err := remote.RunServeCLI(os.Args[2:], version); err != nil {
				log.Fatal(err)
			}
			return
		case "relay":
			if err := remote.RunRelayCLI(os.Args[2:], version); err != nil {
				log.Fatal(err)
			}
			return
		}
	}

	if err := cacheBundledTerminal(); err != nil {
		log.Printf("prepare bundled terminal library: %v", err)
	}

	// Hydrate PATH from the user's login shell before probing CLIs or running
	// git/gh, because macOS GUI apps launched from Finder only receive launchd's
	// minimal /usr/bin:/bin:/usr/sbin:/sbin.
	agent.HydrateShellPATH()

	app := coveui.NewApp()
	app.AppVersion = version
	app.Updater = updater.NewClient()
	if prefsPath, err := config.DefaultPath(); err == nil {
		if prefs, err := config.Load(prefsPath); err == nil {
			app.ApplyPreferences(prefsPath, prefs)
			if runtime.GOOS == "darwin" {
				if executable, err := os.Executable(); err == nil {
					app.EnableBackgroundRuns(remote.NewDesktopClient(prefsPath, executable))
				}
			}
		}
	}
	app.EnableLiveRuntime()
	if app.MobileSyncEnabled {
		if err := app.StartRemoteServer("0.0.0.0:8420", ""); err != nil {
			log.Printf("mobile LAN sync disabled: %v", err)
		} else {
			log.Printf("mobile LAN sync listening on %s (pairing code: %s)", app.RemoteLANURL(), app.RemotePairingCode())
		}
	}

	// Register before mygo.App.Run so clicking a notification (including one
	// that launches or reactivates Cove on macOS) routes directly to its thread.
	mygo.App.OnNotificationClick(func(id string) {
		app.HandleNotificationClick(id)
	})

	mygo.App.WhenReady(func() {
		if app.LocaleOverride != "" {
			mygo.App.SetLocale(app.LocaleOverride)
		}
		app.OnLocaleChanged = func(locale string) {
			mygo.App.SetMenu(buildMenu(app, locale))
		}
		mygo.App.SetMenu(buildMenu(app, mygo.App.Locale()))
		_ = mygo.App.Dock.SetIcon(appIconPNG)

		app.Win = mygo.NewWindow(mygo.WindowOptions{
			Title:                "Cove",
			Width:                1320,
			Height:               840,
			MinWidth:             880,
			MinHeight:            580,
			TitleBarStyle:        mygo.TitleBarHiddenInset,
			TrafficLightPosition: &mygo.Point{X: 16, Y: 14},
			TitleBarHeight:       40,
			StateKey:             "cove-main",
			Content:              ui.View(app.View),
		})
		_ = app.Win.SetIcon(appIconPNG)
		app.Win.OnClosed(func() {
			app.Close()
		})
		app.RefreshModelCatalogs()
		app.ResumeBackgroundRuns()
		app.StartAutoUpdateCheck()
		app.StartAutoAgentUpdateCheck()
		app.StartQuotaPolling()
		app.StartPRPolling()
		app.StartOverlapPolling()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
