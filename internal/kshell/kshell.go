// Package kshell is kube's own shell: a POSIX shell interpreter compiled into the
// kube binary (mvdan.cc/sh), so the Kube Shell behaves the same on Windows, macOS
// and Linux without Git Bash or any system shell. `kube ...` inside it runs this
// same binary; programs on PATH run as usual; on systems without coreutils (Windows)
// the common file commands are built in (see coreutils.go).
package kshell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/term"
	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/interp"
	"mvdan.cc/sh/v3/syntax"

	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

// Version is shown in the banner; main sets it.
var Version = "dev"

func environ() expand.Environ {
	env := os.Environ()
	self, _ := os.Executable()
	path := paths.PathWithBin()
	if self != "" {
		path = filepath.Dir(self) + string(os.PathListSeparator) + path
	}
	env = append(env, "PATH="+path, "KUBE_AI=1", "KUBE_SHELL=1")
	if os.Getenv("HOME") == "" { // Windows has USERPROFILE; scripts expect $HOME
		if h, err := os.UserHomeDir(); err == nil {
			env = append(env, "HOME="+h)
		}
	}
	return expand.ListEnviron(env...)
}

// execMiddleware routes `kube` to this binary and fills in missing coreutils.
// At the interactive prompt, a command that is not found also gets a hint on how to ask kube.
func execMiddleware(interactive bool) func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc { return execWith(next, interactive) }
}

func execWith(next interp.ExecHandlerFunc, interactive bool) interp.ExecHandlerFunc {
	return func(ctx context.Context, args []string) error {
		hc := interp.HandlerCtx(ctx)
		if args[0] == "kube" {
			if self, err := os.Executable(); err == nil {
				args = append([]string{self}, args[1:]...)
			}
			return next(ctx, args)
		}
		if fn, ok := builtins[args[0]]; ok {
			if _, err := interp.LookPathDir(hc.Dir, hc.Env, args[0]); err != nil {
				return fn(hc, args[1:])
			}
		}
		err := next(ctx, args)
		if interactive && !strings.ContainsAny(args[0], `/\`) {
			if _, lookErr := interp.LookPathDir(hc.Dir, hc.Env, args[0]); lookErr != nil {
				// probably English typed as a command: show how to ask kube
				fmt.Fprintf(hc.Stderr, "To ask kube in English, type it without \"!\" in prompt mode (! switches modes), or: kube %s\n", strconv.Quote(strings.Join(args, " ")))
			}
		}
		return err
	}
}

func newRunner(stdin io.Reader, stdout, stderr io.Writer, interactive bool) (*interp.Runner, error) {
	return interp.New(
		interp.Interactive(interactive),
		interp.Env(environ()),
		interp.StdIO(stdin, stdout, stderr),
		interp.ExecHandlers(execMiddleware(interactive)),
	)
}

// RunScript runs one command line (or script) in a fresh kube shell and returns its exit code.
func RunScript(script string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	prog, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return 2, err
	}
	r, err := newRunner(stdin, stdout, stderr, false)
	if err != nil {
		return 1, err
	}
	err = r.Run(context.Background(), prog)
	var es interp.ExitStatus
	if errors.As(err, &es) {
		return int(es), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// REPL runs the interactive Kube Shell until `exit`.
func REPL() error {
	enableVT()
	r, err := newRunner(os.Stdin, os.Stdout, os.Stderr, true)
	if err != nil {
		return err
	}
	if rc := filepath.Join(paths.Home(), "kuberc"); fileExists(rc) {
		if b, err := os.ReadFile(rc); err == nil {
			if prog, err := syntax.NewParser().Parse(strings.NewReader(string(b)), rc); err == nil {
				_ = r.Run(context.Background(), prog)
			}
		}
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		prog, err := syntax.NewParser().Parse(os.Stdin, "")
		if err != nil {
			return err
		}
		return r.Run(context.Background(), prog)
	}

	// Keep Ctrl+C for the running program; the shell itself survives it.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		for range sig {
		}
	}()

	banner()
	hist := loadHistory()
	var buf strings.Builder
	lastOK := true
	shellMode := false
	// The line editor records each line in history as typed ("!" included).
	for {
		p := prompt(r.Dir, lastOK, shellMode)
		if buf.Len() > 0 {
			p = ui.Dim(sym("…", ">") + " ")
		}
		line, err := readLine(p, hist, r.Dir, shellMode)
		if errors.Is(err, io.EOF) {
			// Ctrl+C and Ctrl+D both arrive as EOF from the line editor: drop the line, keep the shell.
			if buf.Len() > 0 {
				buf.Reset()
			} else {
				fmt.Println(ui.Dim("(type exit to leave)"))
			}
			continue
		}
		if err != nil {
			return err
		}
		var src string
		if buf.Len() > 0 {
			src = line // continuing a shell command over several lines
		} else {
			act, text := route(line, shellMode)
			switch act {
			case nothing:
				continue
			case showHelp:
				modeHelp()
				continue
			case toggleMode:
				shellMode = !shellMode
				if shellMode {
					fmt.Println(ui.Dim("  shell mode: lines run as commands. Type ! to go back to asking kube."))
				} else {
					fmt.Println(ui.Dim("  prompt mode: type what you want in English; !<command> runs a command."))
				}
				continue
			case askKube:
				src = askScript(text)
			case runShell:
				if text == "" {
					continue
				}
				src = text
			}
		}
		buf.WriteString(src)
		buf.WriteByte('\n')
		prog, err := syntax.NewParser().Parse(strings.NewReader(buf.String()), "")
		if syntax.IsIncomplete(err) {
			continue
		}
		whole := strings.TrimSpace(buf.String())
		buf.Reset()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		if whole == "" {
			continue
		}
		err = r.Run(context.Background(), prog)
		var es interp.ExitStatus
		lastOK = err == nil || (errors.As(err, &es) && es == 0)
		if r.Exited() {
			return nil
		}
	}
}

func readLine(prompt string, hist *history, dir string, shellMode bool) (string, error) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer term.Restore(fd, state)
	t := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{os.Stdin, os.Stdout}, prompt)
	t.History = hist
	t.AutoCompleteCallback = func(line string, pos int, key rune) (string, int, bool) {
		if key != '\t' {
			return "", 0, false
		}
		return complete(line, pos, dir, shellMode)
	}
	// Some terminals (and pseudo-terminals) report 0x0; the editor then wraps after every character.
	w, h, err := term.GetSize(fd)
	if err != nil || w <= 0 {
		w, h = 120, 40
	}
	_ = t.SetSize(w, h)
	return t.ReadLine()
}

// complete does file-name completion on the last word (and command names for the first word).
// In prompt mode only a "!" line completes command names.
func complete(line string, pos int, dir string, shellMode bool) (string, int, bool) {
	head, tailPart := line[:pos], line[pos:]
	start := strings.LastIndexAny(head, " \t") + 1
	cmdStart := 0
	if strings.HasPrefix(head, "!") {
		cmdStart = 1
		if start == 0 {
			start = 1
		}
	} else if !shellMode {
		cmdStart = -1
	}
	word := head[start:]
	var cands []string
	if start == cmdStart && !strings.ContainsAny(word, `/\`) {
		cands = commandNames(word)
	} else {
		cands = fileNames(dir, word)
	}
	if len(cands) == 0 {
		return "", 0, false
	}
	pick := commonPrefix(cands)
	if len(cands) > 1 && pick == word {
		fmt.Print("\r\n" + strings.Join(cands, "  ") + "\r\n")
		return line, pos, true
	}
	if len(cands) == 1 && !strings.HasSuffix(pick, "/") {
		pick += " "
	}
	newLine := head[:start] + pick + tailPart
	return newLine, start + len(pick), true
}

func fileNames(dir, word string) []string {
	base := filepath.Dir(filepath.FromSlash(word + "x"))
	prefix := filepath.Base(word + "x")
	prefix = prefix[:len(prefix)-1]
	root := base
	if !filepath.IsAbs(root) {
		root = filepath.Join(dir, base)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			p := e.Name()
			if base != "." {
				p = filepath.ToSlash(filepath.Join(base, e.Name()))
			}
			if e.IsDir() {
				p += "/"
			}
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func commandNames(prefix string) []string {
	seen := map[string]bool{}
	for _, b := range []string{"kube", "cd", "exit", "export", "echo", "pwd", "history"} {
		seen[b] = true
	}
	for b := range builtins {
		seen[b] = true
	}
	for _, d := range filepath.SplitList(paths.PathWithBin()) {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			n := e.Name()
			if runtime.GOOS == "windows" {
				n = strings.TrimSuffix(n, ".exe")
			}
			seen[n] = true
		}
	}
	var out []string
	for n := range seen {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

func commonPrefix(s []string) string {
	p := s[0]
	for _, x := range s[1:] {
		for !strings.HasPrefix(x, p) {
			p = p[:len(p)-1]
		}
	}
	return p
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
