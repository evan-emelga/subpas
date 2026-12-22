//go:build !windows

package media

import (
	"os/exec"

	"golang.org/x/sys/unix"
)

func hideWindow(*exec.Cmd) {}

func freeSpace(dir string) (int64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}
