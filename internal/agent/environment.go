package agent

// Environment checks: things a plan needs that are not in the plan's power to fix
// (a program that is not installed, Docker that is not running, a cluster that does
// not answer). These are explained to the user; they are never "repaired" by
// rewriting commands.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/check"
	"github.com/mudassarm30/kube-ai/internal/install"
	"github.com/mudassarm30/kube-ai/internal/kshell"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/paths"
)

// App is software kube cannot install for you (a desktop application or a system
// service), with where to get it.
type App struct {
	Name string
	Get  map[string]string // by GOOS; "" = any
}

var apps = map[string]App{
	"docker": {Name: "Docker", Get: map[string]string{
		"windows": "Install Docker Desktop from https://www.docker.com/products/docker-desktop/ and start it.",
		"darwin":  "Install Docker Desktop from https://www.docker.com/products/docker-desktop/ and start it.",
		"":        "Install Docker Engine (https://docs.docker.com/engine/install/) and start it: sudo systemctl start docker.",
	}},
	"podman": {Name: "Podman", Get: map[string]string{"": "Install Podman from https://podman.io/docs/installation and start it."}},
	"git":    {Name: "Git", Get: map[string]string{"": "Install Git from https://git-scm.com/downloads."}},
	"containerd": {Name: "containerd", Get: map[string]string{
		"": "Install containerd with your package manager (for example: sudo apt-get install -y containerd) and start it."}},
}

func appFor(name string) (App, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, alias := range []string{"docker-desktop", "docker desktop", "docker-engine", "dockerd"} {
		if name == alias {
			name = "docker"
		}
	}
	a, ok := apps[name]
	return a, ok
}

func (a App) how() string {
	if h, ok := a.Get[runtime.GOOS]; ok {
		return h
	}
	return a.Get[""]
}

// shellWords are the kube shell's own commands; they never need installing.
var shellWords = map[string]bool{
	"cd": true, "echo": true, "export": true, "pwd": true, "set": true, "unset": true, "test": true, "[": true,
	"true": true, "false": true, "exit": true, "read": true, "printf": true, "source": true, ".": true, "eval": true,
	"exec": true, "shift": true, "type": true, "wait": true, "alias": true, "kube": true, "for": true, "if": true,
	"while": true, "do": true, "done": true, "then": true, "fi": true, "else": true, "case": true, "esac": true,
}

func onPath(name string) bool {
	if _, err := exec.LookPath(name); err == nil {
		return true
	}
	for _, cand := range []string{name, name + ".exe"} {
		if _, err := os.Stat(filepath.Join(paths.Bin(), cand)); err == nil {
			return true
		}
	}
	return false
}

// MissingPrograms lists programs a plan runs that are not on this computer.
func MissingPrograms(p *Plan, lf *lock.File) []string {
	seen := map[string]bool{}
	var out []string
	for _, st := range p.Steps {
		first := strings.Split(st.Command, "\n")[0]
		for _, seg := range regexp.MustCompile(`\|\||&&|[|;]`).Split(first, -1) {
			args := check.ShellFields(seg)
			for len(args) > 0 && (args[0] == "sudo" || strings.Contains(args[0], "=")) {
				args = args[1:]
			}
			if len(args) == 0 {
				continue
			}
			name := strings.TrimSuffix(filepath.Base(args[0]), ".exe")
			if seen[name] || shellWords[name] || kshell.IsBuiltin(name) || strings.HasPrefix(name, "$") {
				continue
			}
			seen[name] = true
			if t, ok := lf.Tools[name]; ok && t.Path != "" {
				continue
			}
			if !onPath(name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// Problem is an environment problem, explained to the user instead of acted on.
type Problem struct{ Message string }

// Preflight finds what would make the plan fail before it runs: programs that are
// not installed, and prerequisites (like Docker for kind) that are missing or stopped.
func Preflight(p *Plan, lf *lock.File) []Problem {
	var out []Problem
	for _, name := range MissingPrograms(p, lf) {
		switch {
		case install.Recipes[name] != nil:
			out = append(out, Problem{name + " isn't installed. kube can install it: kube install " + name})
		default:
			if a, ok := appFor(name); ok {
				out = append(out, Problem{a.Name + " isn't installed on this computer, and kube can't install it for you. " + a.how()})
			} else {
				out = append(out, Problem{"The plan uses `" + name + "`, which isn't installed on this computer."})
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	used := map[string]bool{}
	for _, st := range p.Steps {
		if args := check.ShellFields(strings.Split(st.Command, "\n")[0]); len(args) > 0 {
			used[strings.TrimSuffix(filepath.Base(args[0]), ".exe")] = true
		}
	}
	for name := range used {
		r := install.Recipes[name]
		if r == nil {
			continue
		}
		for _, need := range r.Needs {
			if msg := prereqProblem(name, need); msg != "" {
				out = append(out, Problem{msg})
			}
		}
	}
	return out
}

func prereqProblem(tool string, need install.Prereq) string {
	installed := false
	for i, prog := range need.AnyOf {
		if !onPath(prog) {
			continue
		}
		installed = true
		if i < len(need.Running) && isRunning(need.Running[i]) {
			return ""
		}
	}
	a, _ := appFor(need.AnyOf[0])
	if !installed {
		return tool + " needs " + need.Name + ", which isn't installed on this computer. " + a.how()
	}
	if runtime.GOOS == "linux" {
		return tool + " needs " + need.Name + ", which is installed but not running. Start it: sudo systemctl start docker"
	}
	return tool + " needs " + need.Name + ", which is installed but not running. Start Docker Desktop and wait until it says it is running."
}

func isRunning(cmd []string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, cmd[0], cmd[1:]...).Run() == nil
}

// Failure classes.
const (
	FailPlan        = "plan"        // the command itself is wrong: repairable
	FailMissing     = "missing"     // a program is not installed
	FailNotRunning  = "not-running" // Docker (or similar) is not running
	FailUnreachable = "unreachable" // no cluster answers
	FailPermission  = "permission"
	FailOther       = "other"
)

var failRes = []struct {
	class string
	re    *regexp.Regexp
}{
	{FailMissing, regexp.MustCompile(`(?i)executable file not found|command not found|is not recognized as an internal or external command|no such file or directory.*(docker|podman)|cannot find the file specified`)},
	{FailNotRunning, regexp.MustCompile(`(?i)cannot connect to the docker daemon|docker daemon is not running|error during connect|is the docker daemon running|docker_engine|dockerDesktopLinuxEngine`)},
	{FailPermission, regexp.MustCompile(`(?i)permission denied|access is denied|forbidden|unauthorized|requires root|must be run as root`)},
	{FailUnreachable, regexp.MustCompile(`(?i)connection refused|connection to the server .* was refused|actively refused|unable to connect to the server|no such host|i/o timeout|context deadline exceeded|couldn't get current server api group list`)},
	{FailPlan, regexp.MustCompile(`(?i)unknown flag|unknown shorthand flag|unknown command|doesn't have a resource type|invalid argument|invalid value|error: unknown|is not a valid|required flag|accepts \d+ arg|error parsing|error validating|unrecognized`)},
}

// ClassifyFailure says what kind of failure a command's output describes.
func ClassifyFailure(output string) string {
	for _, f := range failRes {
		if f.re.MatchString(output) {
			return f.class
		}
	}
	return FailOther
}
