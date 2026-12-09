package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	m "github.com/egoist/mygo/ui"

	"github.com/gzp233/goWrite/internal/assets"
	"github.com/gzp233/goWrite/internal/config"
	"github.com/gzp233/goWrite/internal/store"
	appUI "github.com/gzp233/goWrite/internal/ui"
	"github.com/gzp233/goWrite/internal/updater"
)

func main() {
	if updater.RunInstallHelper(os.Args[1:]) {
		return
	}
	cfgPath, err := config.UserConfigPath()
	if err != nil {
		cfgPath = "config.local.yaml"
	}
	cfg, err := config.LoadOrInit(cfgPath, "config.local.yaml")
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if err := config.ValidateWorkspace(cfg.WorkspaceDir, cfgPath); err != nil {
		log.Fatal(err)
	}

	repo := store.NewFSRepo(cfg.WorkspaceDir)
	if err := repo.EnsureBootstrap(); err != nil {
		log.Fatalf("bootstrap workspace: %v", err)
	}

	idx, err := store.OpenSQLiteIndex(filepath.Join(cfg.WorkspaceDir, ".cache", "index.db"))
	if err != nil {
		log.Fatalf("open sqlite index: %v", err)
	}

	var watcher *store.Watcher
	watcher, err = store.StartWatcher(cfg.WorkspaceDir, func(path string) {
		// Files can change behind the app: a second editor, git checkout, or
		// the cloud sync engine. Reload them into the UI and reindex only the
		// affected book; dropping the event makes the next save overwrite the
		// newer file.
		appUI.NotifyExternalChange(path)
	})
	if err != nil {
		log.Printf("watcher disabled: %v", err)
	} else {
		repo.OnWrite = watcher.MarkSelfWrite
	}

	app, err := appUI.NewApp(cfg, cfgPath, repo, idx, watcher)
	if err != nil {
		log.Fatalf("init app: %v", err)
	}
	appUI.SetExternalChangeHandler(app)

	var installation *updater.Installation
	app.StartUpdateInstall = func(staged *updater.StagedUpdate) error {
		plan, err := updater.StartInstallation(staged)
		if err != nil {
			return err
		}
		installation = plan
		mygo.App.Quit()
		return nil
	}

	mygo.App.SetName("GoWrite")
	mygo.App.OnWindowAllClosed(func() {
		if runtime.GOOS != "darwin" {
			mygo.App.Quit()
		}
	})
	mygo.App.OnBeforeQuit(func(event *mygo.QuitEvent) {
		if !app.CanCloseEditor("关闭软件自动保存", mygo.App.Quit) {
			event.PreventDefault()
		}
	})
	mygo.App.OnQuitCanceled(func() {
		if installation != nil {
			installation.Cancel()
			installation = nil
			app.UpdateInstallCanceled()
		}
	})
	mygo.App.OnQuit(func() {
		app.StopBackground()
		if installation != nil {
			if err := installation.Approve(); err != nil {
				log.Printf("approve update: %v", err)
			}
		}
	})

	mygo.App.WhenReady(func() {
		if len(assets.AppIconPNG) > 0 {
			_ = mygo.App.Dock.SetIcon(assets.AppIconPNG)
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:    "GoWrite",
			Width:    1340,
			Height:   860,
			MinWidth: 960,
			StateKey: "gowrite-main",
			Content:  m.View(app.View),
		})
		app.Win = win
		if len(assets.AppIconPNG) > 0 {
			_ = win.SetIcon(assets.AppIconPNG)
		}
		win.OnClose(func(event *mygo.CloseEvent) {
			if !app.CanCloseEditor("关闭窗口自动保存", func() { win.Close() }) {
				event.PreventDefault()
			}
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
