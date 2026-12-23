//go:build !windows

package update

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const fileType = "macos.dmg"

// Installed returns the path of this app. It returns "" if the app cannot
// replace itself, for example because it runs from the disk image.
func Installed() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if filepath.Ext(app) != ".app" || strings.Contains(app, "/AppTranslocation/") || !writable(filepath.Dir(app)) {
		return ""
	}
	return app
}

// The change is one step here, so a shutdown is no problem.
func systemCloses() bool { return false }

func install(file, app string, restart bool) error {
	// The new copy must be on the same disk, so that the change is one step.
	work, err := os.MkdirTemp(filepath.Dir(app), ".subpas-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	image, fresh, old := filepath.Join(work, "image"), filepath.Join(work, "new.app"), filepath.Join(work, "old.app")

	if err := run("hdiutil", "attach", "-quiet", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", image, file); err != nil {
		return err
	}
	err = run("ditto", filepath.Join(image, "SubPas.app"), fresh)
	if e := run("hdiutil", "detach", "-quiet", "-force", image); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err := run("codesign", "--verify", "--deep", "--strict", fresh); err != nil {
		return err
	}
	if err := os.Rename(app, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, app); err != nil {
		return fmt.Errorf("%w, back to the old version: %v", err, os.Rename(old, app))
	}
	if restart {
		return run("open", "-n", app)
	}
	return nil
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}
