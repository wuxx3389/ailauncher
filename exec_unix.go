//go:build !windows

package tcp

import "os/exec"

func execCmd(name string, args ...string) interface{ Output() ([]byte, error) } {
	return exec.Command(name, args...)
}
