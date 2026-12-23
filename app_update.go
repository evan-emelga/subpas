package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/evan-emelga/subpas/internal/update"
)

//go:embed wails.json
var project []byte

// The update test in CI sets these two at build time.
var (
	version  = productVersion()
	releases = "https://github.com/evan-emelga/subpas/releases"

	testVersion, testReleases string
)

func init() {
	if testVersion != "" {
		version, releases = testVersion, testReleases
	}
}

func productVersion() string {
	var p struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(project, &p); err != nil {
		log.Fatal(err)
	}
	return p.Info.ProductVersion
}

// agent is how the app names itself on the internet.
func agent() string { return "SubPas/" + version }

// Version is the version of this app.
func (a *App) Version() string { return version }

// NewVersion tells the window about a newer version.
type NewVersion struct {
	Version string `json:"version"`
	Ready   bool   `json:"ready"` // downloaded, and the app can install it
}

// watchUpdates looks for a new version now and every 6 hours. A laptop that just
// started can be without internet for a moment, so an error waits only 5 minutes.
func (a *App) watchUpdates() {
	for {
		wait := 6 * time.Hour
		if err := a.checkUpdate(); err != nil {
			log.Println("update:", err)
			wait = 5 * time.Minute
		}
		time.Sleep(wait)
	}
}

func (a *App) checkUpdate() error {
	source := update.Source{Releases: releases, Agent: agent()}
	latest, err := source.Latest(context.Background(), version)
	if err != nil {
		return err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(cache, "SubPas", "update")
	if latest == nil {
		return os.RemoveAll(dir) // this is the newest version, so the old download can go
	}
	var ready *update.Update
	if update.Installed() != "" && !latest.Failed(dir) {
		if ready, err = source.Download(context.Background(), latest, dir); err != nil {
			return err
		}
	}
	a.mu.Lock()
	a.latest, a.ready = latest, ready
	a.mu.Unlock()
	runtime.EventsEmit(a.ctx, "update", a.Update())
	return nil
}

// Update returns the newer version, or nil.
func (a *App) Update() *NewVersion {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.latest == nil {
		return nil
	}
	return &NewVersion{Version: a.latest.Version, Ready: a.ready != nil}
}

// InstallUpdate starts the new version. If the app cannot install it, the
// download page opens.
func (a *App) InstallUpdate() {
	a.mu.Lock()
	latest, ready := a.latest, a.ready
	a.restart = ready != nil
	a.mu.Unlock()
	if ready != nil {
		runtime.Quit(a.ctx) // shutdown installs it
	} else if latest != nil {
		runtime.BrowserOpenURL(a.ctx, latest.Page)
	}
}

// raise puts the window above the others. After an update, the installer starts
// the app, and Windows opens a window behind the others if a program in the
// background starts it.
func raise(ctx context.Context) {
	if goruntime.GOOS != "windows" {
		return
	}
	time.Sleep(500 * time.Millisecond) // the window is visible a moment after this call
	runtime.WindowSetAlwaysOnTop(ctx, true)
	runtime.WindowSetAlwaysOnTop(ctx, false)
}

// applyUpdate runs after the window is closed.
func (a *App) applyUpdate() {
	a.mu.Lock()
	ready, restart := a.ready, a.restart
	a.mu.Unlock()
	if ready == nil {
		return
	}
	if err := ready.Apply(update.Installed(), restart); err != nil {
		log.Println("update:", err)
	}
}
