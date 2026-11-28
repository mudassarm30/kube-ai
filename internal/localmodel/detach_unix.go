//go:build !windows

package localmodel

import (
	"os"
	"os/exec"
	"syscall"
)

// detach starts the server in its own session, so closing the terminal does not stop it.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func alive(p *os.Process) bool { return p.Signal(syscall.Signal(0)) == nil }
