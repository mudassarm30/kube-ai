package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Git Bash's window (mintty) and tmux inside it give programs an MSYS pseudo-terminal:
// to a Windows program that is a named pipe, not a console, so the Kube Shell and
// kube's questions cannot read keys. winpty (shipped with Git for Windows) bridges
// the two; kube runs itself under it.
func msysPTY(f *os.File) bool {
	h := windows.Handle(f.Fd())
	if t, err := windows.GetFileType(h); err != nil || t != windows.FILE_TYPE_PIPE {
		return false
	}
	var buf [1024]byte // FILE_NAME_INFO: a uint32 length in bytes, then UTF-16
	if err := windows.GetFileInformationByHandleEx(h, windows.FileNameInfo, &buf[0], uint32(len(buf))); err != nil {
		return false
	}
	n := *(*uint32)(unsafe.Pointer(&buf[0])) / 2
	if n > (uint32(len(buf))-4)/2 {
		n = (uint32(len(buf)) - 4) / 2
	}
	name := string(utf16.Decode(unsafe.Slice((*uint16)(unsafe.Pointer(&buf[4])), n)))
	return (strings.Contains(name, "msys-") || strings.Contains(name, "cygwin-")) && strings.Contains(name, "-pty")
}

// reexecUnderWinpty runs kube again under winpty when it was started in an MSYS terminal.
// It returns false when there is nothing to do (a real console, or winpty already in use).
func reexecUnderWinpty(args []string) bool {
	if os.Getenv("KUBE_NO_WINPTY") != "" || !msysPTY(os.Stdin) || !msysPTY(os.Stdout) {
		return false
	}
	w, err := exec.LookPath("winpty")
	if err != nil {
		os.Stderr.WriteString("kube: this terminal (Git Bash/mintty or tmux) is not a Windows console, so kube can't read keys here.\n" +
			"  Run it through winpty (part of Git for Windows): winpty kube ...\n" +
			"  or use PowerShell, Windows Terminal or the Kube Shell shortcut.\n")
		return false
	}
	self, err := os.Executable()
	if err != nil {
		return false
	}
	cmd := exec.Command(w, append([]string{self}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "KUBE_NO_WINPTY=1") // once is enough
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		os.Exit(ee.ExitCode())
	}
	if err != nil {
		os.Stderr.WriteString("kube: winpty: " + err.Error() + "\n")
		os.Exit(1)
	}
	os.Exit(0)
	return true
}
