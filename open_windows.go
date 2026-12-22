package main

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func openFile(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
}

func revealFile(path string) error {
	cmd := exec.Command("explorer.exe")
	// Explorer needs the quotes only around the path, so set the line by hand.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	return cmd.Start()
}
