// Package osshell runs commands and interactive sessions with the right shell on each OS.
package osshell

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mudassarm30/kube-ai/internal/kshell"
	"github.com/mudassarm30/kube-ai/internal/paths"
)

type Shell struct {
	Name string // bash, zsh, sh, pwsh, powershell, cmd
	Path string
}

// Detect returns kube's own built-in shell, the same on every OS. Set
// KUBE_SYSTEM_SHELL=1 to use the system shell instead (see System).
func Detect() Shell {
	if os.Getenv("KUBE_SYSTEM_SHELL") == "" {
		return Shell{Name: "kube", Path: "(built-in)"}
	}
	return System()
}

// System picks the system shell: $SHELL on Unix; on Windows Git Bash if present, else PowerShell, else cmd.
func System() Shell {
	if runtime.GOOS != "windows" {
		if s := os.Getenv("SHELL"); s != "" {
			return Shell{Name: filepath.Base(s), Path: s}
		}
		for _, n := range []string{"bash", "sh"} {
			if p, err := exec.LookPath(n); err == nil {
				return Shell{Name: n, Path: p}
			}
		}
		return Shell{Name: "sh", Path: "/bin/sh"}
	}
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Git", "bin", "bash.exe"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return Shell{Name: "bash", Path: c}
		}
	}
	for _, n := range []string{"pwsh", "powershell"} {
		if p, err := exec.LookPath(n); err == nil {
			return Shell{Name: n, Path: p}
		}
	}
	return Shell{Name: "cmd", Path: "cmd.exe"}
}

// Dialect names what kind of command lines this shell expects, for the model.
func (s Shell) Dialect() string {
	switch s.Name {
	case "kube":
		return "POSIX shell (kube built-in: sh syntax on every OS)"
	case "pwsh", "powershell":
		return "PowerShell"
	case "cmd":
		return "Windows cmd.exe"
	default:
		return "POSIX shell (" + s.Name + ")"
	}
}

func (s Shell) commandArgs(line string) []string {
	switch s.Name {
	case "pwsh", "powershell":
		return []string{"-NoProfile", "-Command", line}
	case "cmd":
		return []string{"/C", line}
	default:
		return []string{"-c", line}
	}
}

func env() []string {
	return append(os.Environ(), "PATH="+paths.PathWithBin(), "KUBE_AI=1")
}

// Run executes one command line, streaming output, and returns its exit code and a tail of the output.
func (s Shell) Run(line string) (int, string) {
	if s.Name == "kube" {
		var buf tail
		code, err := kshell.RunScript(line, os.Stdin, io.MultiWriter(os.Stdout, &buf), io.MultiWriter(os.Stderr, &buf))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			fmt.Fprintln(&buf, err)
		}
		return code, buf.String()
	}
	cmd := exec.Command(s.Path, s.commandArgs(line)...)
	cmd.Env = env()
	var buf tail
	cmd.Stdin = os.Stdin
	cmd.Stdout = io.MultiWriter(os.Stdout, &buf)
	cmd.Stderr = io.MultiWriter(os.Stderr, &buf)
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return code, buf.String()
}

// Capture runs one command line without showing its output, and returns its exit
// code and output (the last 8 KB). Standard input is empty, so nothing can block on it.
func (s Shell) Capture(line string) (int, string) {
	var buf tail
	if s.Name == "kube" {
		code, err := kshell.RunScript(line, strings.NewReader(""), &buf, &buf)
		if err != nil {
			fmt.Fprintln(&buf, err)
		}
		return code, buf.String()
	}
	cmd := exec.Command(s.Path, s.commandArgs(line)...)
	cmd.Env = env()
	cmd.Stdin = strings.NewReader("")
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return code, buf.String()
}

// Interactive starts the user's real shell with kube's bin folder on PATH and a
// "(kube)" prompt marker. Every normal command behaves exactly as in that shell;
// `kube "<prompt>"` is just the kube binary, found on PATH.
func (s Shell) Interactive() error {
	if s.Name == "kube" {
		return kshell.REPL()
	}
	self, _ := os.Executable()
	e := env()
	if self != "" {
		e = append(e, "PATH="+filepath.Dir(self)+string(os.PathListSeparator)+paths.PathWithBin())
	}
	var args []string
	switch s.Name {
	case "bash":
		rc := filepath.Join(paths.Home(), "kube.bashrc")
		_ = os.WriteFile(rc, []byte(`[ -f ~/.bashrc ] && . ~/.bashrc
PS1="(kube) ${PS1:-\w \$ }"
`), 0o644)
		args = []string{"--rcfile", rc, "-i"}
	case "pwsh", "powershell":
		args = []string{"-NoExit", "-Command", `function prompt { "(kube) PS $($executionContext.SessionState.Path.CurrentLocation)> " }`}
	case "cmd":
		args = []string{"/K", "prompt (kube) $P$G"}
	default:
		args = []string{"-i"}
	}
	cmd := exec.Command(s.Path, args...)
	cmd.Env = e
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// tail keeps the last 8 KB written to it.
type tail struct{ b bytes.Buffer }

func (t *tail) Write(p []byte) (int, error) {
	t.b.Write(p)
	if t.b.Len() > 8192 {
		rest := t.b.Bytes()[t.b.Len()-8192:]
		t.b.Reset()
		t.b.Write(rest)
	}
	return len(p), nil
}
func (t *tail) String() string { return t.b.String() }
