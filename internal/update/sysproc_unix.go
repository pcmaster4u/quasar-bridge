//go:build unix

package update

import (
	"os/exec"
	"syscall"
)

// detach starts the command in its own session so it survives the bridge restart.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
