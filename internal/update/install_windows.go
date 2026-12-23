package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

const fileType = "windows-setup.exe"

// Installed returns the folder of this app. It returns "" for the portable
// version, and for a folder that needs administrator rights.
func Installed() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(dir, "uninstall.exe")); err != nil || !writable(dir) {
		return ""
	}
	return dir
}

// systemCloses tells if Windows shuts down, because it can stop the installer
// before all files are complete.
func systemCloses() bool {
	const shuttingDown = 0x2000
	on, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics").Call(shuttingDown)
	return on != 0
}

func install(file, app string, restart bool) error {
	line := `"` + file + `" /S /UPDATE`
	if restart {
		line += " /RESTART"
	}
	cmd := exec.Command(file)
	// The folder must be the last option, without quotes. So set the line by hand.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line + " /D=" + app}
	return cmd.Start()
}
