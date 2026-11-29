package kshell

// Built-in fallbacks for common file commands. They run only when no program of
// that name is on PATH, which in practice means plain Windows: there the Kube Shell
// still has ls, cat, grep and friends, so scripts and model-written plans behave the
// same on every OS. On Linux and macOS the system's own commands are used.

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/interp"
)

type builtinFunc func(hc interp.HandlerContext, args []string) error

var builtins map[string]builtinFunc

func init() {
	builtins = map[string]builtinFunc{
		"ls": ls, "cat": cat, "cp": cp, "mv": mv, "rm": rm, "mkdir": mkdir, "touch": touch,
		"head": headTail(true), "tail": headTail(false), "grep": grep, "wc": wc, "which": which,
		"clear": clear, "sleep": sleep, "env": env, "basename": basename, "dirname": dirname, "uname": uname,
	}
}

func fail(hc interp.HandlerContext, name string, err error) error {
	fmt.Fprintf(hc.Stderr, "%s: %v\n", name, err)
	return interp.ExitStatus(1)
}

func abs(hc interp.HandlerContext, p string) string {
	p = filepath.FromSlash(p)
	if strings.HasPrefix(p, "~") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, p[1:])
		}
	}
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(hc.Dir, p)
}

// flags splits leading single-dash flags ("-la" → l, a) from operands.
func flags(args []string) (map[rune]bool, []string) {
	f := map[rune]bool{}
	for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && args[0] != "--" {
		for _, c := range args[0][1:] {
			f[c] = true
		}
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	return f, args
}

func ls(hc interp.HandlerContext, args []string) error {
	f, ops := flags(args)
	if len(ops) == 0 {
		ops = []string{"."}
	}
	for _, op := range ops {
		p := abs(hc, op)
		st, err := os.Stat(p)
		if err != nil {
			return fail(hc, "ls", err)
		}
		var entries []os.FileInfo
		if st.IsDir() {
			des, err := os.ReadDir(p)
			if err != nil {
				return fail(hc, "ls", err)
			}
			for _, d := range des {
				if !f['a'] && strings.HasPrefix(d.Name(), ".") {
					continue
				}
				if fi, err := d.Info(); err == nil {
					entries = append(entries, fi)
				}
			}
		} else {
			entries = []os.FileInfo{st}
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		if len(ops) > 1 {
			fmt.Fprintf(hc.Stdout, "%s:\n", op)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			if f['l'] {
				fmt.Fprintf(hc.Stdout, "%s %10d %s %s\n", e.Mode(), e.Size(), e.ModTime().Format("Jan _2 15:04"), name)
			} else {
				fmt.Fprintln(hc.Stdout, name)
			}
		}
	}
	return nil
}

func eachInput(hc interp.HandlerContext, name string, files []string, fn func(io.Reader, string) error) error {
	if len(files) == 0 {
		return fn(hc.Stdin, "")
	}
	for _, p := range files {
		if p == "-" {
			if err := fn(hc.Stdin, ""); err != nil {
				return err
			}
			continue
		}
		fh, err := os.Open(abs(hc, p))
		if err != nil {
			return fail(hc, name, err)
		}
		err = fn(fh, p)
		fh.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func cat(hc interp.HandlerContext, args []string) error {
	_, files := flags(args)
	return eachInput(hc, "cat", files, func(r io.Reader, _ string) error {
		_, err := io.Copy(hc.Stdout, r)
		return err
	})
}

func copyPath(src, dst string, recursive bool) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if st.IsDir() {
		if !recursive {
			return fmt.Errorf("%s is a directory (use -r)", src)
		}
		return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			t := filepath.Join(dst, rel)
			if fi.IsDir() {
				return os.MkdirAll(t, fi.Mode()|0o700)
			}
			return copyFile(p, t, fi.Mode())
		})
	}
	return copyFile(src, dst, st.Mode())
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// target resolves the destination: into dst when it is a directory.
func target(hc interp.HandlerContext, src, dst string) string {
	d := abs(hc, dst)
	if st, err := os.Stat(d); err == nil && st.IsDir() {
		return filepath.Join(d, filepath.Base(src))
	}
	return d
}

func cp(hc interp.HandlerContext, args []string) error {
	f, ops := flags(args)
	if len(ops) < 2 {
		return fail(hc, "cp", fmt.Errorf("usage: cp [-r] SRC... DST"))
	}
	dst := ops[len(ops)-1]
	for _, s := range ops[:len(ops)-1] {
		if err := copyPath(abs(hc, s), target(hc, s, dst), f['r'] || f['R']); err != nil {
			return fail(hc, "cp", err)
		}
	}
	return nil
}

func mv(hc interp.HandlerContext, args []string) error {
	_, ops := flags(args)
	if len(ops) < 2 {
		return fail(hc, "mv", fmt.Errorf("usage: mv SRC... DST"))
	}
	dst := ops[len(ops)-1]
	for _, s := range ops[:len(ops)-1] {
		if err := os.Rename(abs(hc, s), target(hc, s, dst)); err != nil {
			return fail(hc, "mv", err)
		}
	}
	return nil
}

func rm(hc interp.HandlerContext, args []string) error {
	f, ops := flags(args)
	for _, p := range ops {
		ap := abs(hc, p)
		var err error
		if f['r'] || f['R'] {
			if ap == filepath.VolumeName(ap)+string(filepath.Separator) {
				return fail(hc, "rm", fmt.Errorf("refusing to remove %s", ap))
			}
			err = os.RemoveAll(ap)
		} else {
			err = os.Remove(ap)
		}
		if err != nil && !(f['f'] && os.IsNotExist(err)) {
			return fail(hc, "rm", err)
		}
	}
	return nil
}

func mkdir(hc interp.HandlerContext, args []string) error {
	f, ops := flags(args)
	for _, p := range ops {
		var err error
		if f['p'] {
			err = os.MkdirAll(abs(hc, p), 0o755)
		} else {
			err = os.Mkdir(abs(hc, p), 0o755)
		}
		if err != nil {
			return fail(hc, "mkdir", err)
		}
	}
	return nil
}

func touch(hc interp.HandlerContext, args []string) error {
	_, ops := flags(args)
	now := time.Now()
	for _, p := range ops {
		ap := abs(hc, p)
		if _, err := os.Stat(ap); os.IsNotExist(err) {
			fh, err := os.Create(ap)
			if err != nil {
				return fail(hc, "touch", err)
			}
			fh.Close()
			continue
		}
		if err := os.Chtimes(ap, now, now); err != nil {
			return fail(hc, "touch", err)
		}
	}
	return nil
}

func headTail(head bool) builtinFunc {
	name := map[bool]string{true: "head", false: "tail"}[head]
	return func(hc interp.HandlerContext, args []string) error {
		n := 10
		var files []string
		for i := 0; i < len(args); i++ {
			switch a := args[i]; {
			case a == "-n" && i+1 < len(args):
				n, _ = strconv.Atoi(args[i+1])
				i++
			case strings.HasPrefix(a, "-n"):
				n, _ = strconv.Atoi(a[2:])
			case len(a) > 1 && a[0] == '-':
				if v, err := strconv.Atoi(a[1:]); err == nil {
					n = v
				}
			default:
				files = append(files, a)
			}
		}
		return eachInput(hc, name, files, func(r io.Reader, _ string) error {
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 1<<20), 16<<20)
			var ring []string
			i := 0
			for sc.Scan() {
				if head {
					if i >= n {
						break
					}
					fmt.Fprintln(hc.Stdout, sc.Text())
				} else {
					ring = append(ring, sc.Text())
					if len(ring) > n {
						ring = ring[1:]
					}
				}
				i++
			}
			for _, l := range ring {
				fmt.Fprintln(hc.Stdout, l)
			}
			return sc.Err()
		})
	}
}

func grep(hc interp.HandlerContext, args []string) error {
	f, ops := flags(args)
	if len(ops) == 0 {
		return fail(hc, "grep", fmt.Errorf("usage: grep [-ivnc] PATTERN [FILE...]"))
	}
	pat := ops[0]
	if f['i'] {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return fail(hc, "grep", err)
	}
	files := ops[1:]
	matched := false
	err = eachInput(hc, "grep", files, func(r io.Reader, name string) error {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		count := 0
		for n := 1; sc.Scan(); n++ {
			if re.MatchString(sc.Text()) == f['v'] {
				continue
			}
			matched = true
			count++
			if f['c'] || f['q'] {
				continue
			}
			prefix := ""
			if len(files) > 1 {
				prefix = name + ":"
			}
			if f['n'] {
				prefix += strconv.Itoa(n) + ":"
			}
			fmt.Fprintln(hc.Stdout, prefix+sc.Text())
		}
		if f['c'] {
			fmt.Fprintln(hc.Stdout, count)
		}
		return sc.Err()
	})
	if err != nil {
		return err
	}
	if !matched {
		return interp.ExitStatus(1)
	}
	return nil
}

func wc(hc interp.HandlerContext, args []string) error {
	f, files := flags(args)
	return eachInput(hc, "wc", files, func(r io.Reader, name string) error {
		b, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		lines, words := strings.Count(string(b), "\n"), len(strings.Fields(string(b)))
		switch {
		case f['l']:
			fmt.Fprintf(hc.Stdout, "%d %s\n", lines, name)
		case f['w']:
			fmt.Fprintf(hc.Stdout, "%d %s\n", words, name)
		case f['c']:
			fmt.Fprintf(hc.Stdout, "%d %s\n", len(b), name)
		default:
			fmt.Fprintf(hc.Stdout, "%d %d %d %s\n", lines, words, len(b), name)
		}
		return nil
	})
}

func which(hc interp.HandlerContext, args []string) error {
	status := 0
	for _, a := range args {
		if p, err := interp.LookPathDir(hc.Dir, hc.Env, a); err == nil {
			fmt.Fprintln(hc.Stdout, p)
		} else if _, ok := builtins[a]; ok || a == "kube" {
			fmt.Fprintf(hc.Stdout, "%s: kube shell built-in\n", a)
		} else {
			status = 1
		}
	}
	return interp.ExitStatus(status)
}

func clear(hc interp.HandlerContext, _ []string) error {
	fmt.Fprint(hc.Stdout, "\x1b[H\x1b[2J")
	return nil
}

func sleep(hc interp.HandlerContext, args []string) error {
	if len(args) == 0 {
		return fail(hc, "sleep", fmt.Errorf("missing operand"))
	}
	s, err := strconv.ParseFloat(strings.TrimSuffix(args[0], "s"), 64)
	if err != nil {
		return fail(hc, "sleep", err)
	}
	time.Sleep(time.Duration(s * float64(time.Second)))
	return nil
}

func env(hc interp.HandlerContext, _ []string) error {
	var lines []string
	hc.Env.Each(func(name string, v expand.Variable) bool {
		if v.Exported && v.IsSet() {
			lines = append(lines, name+"="+v.String())
		}
		return true
	})
	sort.Strings(lines)
	for _, l := range lines {
		fmt.Fprintln(hc.Stdout, l)
	}
	return nil
}

func basename(hc interp.HandlerContext, args []string) error {
	if len(args) == 0 {
		return fail(hc, "basename", fmt.Errorf("missing operand"))
	}
	b := filepath.Base(filepath.FromSlash(args[0]))
	if len(args) > 1 {
		b = strings.TrimSuffix(b, args[1])
	}
	fmt.Fprintln(hc.Stdout, b)
	return nil
}

func dirname(hc interp.HandlerContext, args []string) error {
	if len(args) == 0 {
		return fail(hc, "dirname", fmt.Errorf("missing operand"))
	}
	fmt.Fprintln(hc.Stdout, filepath.ToSlash(filepath.Dir(filepath.FromSlash(args[0]))))
	return nil
}

func uname(hc interp.HandlerContext, args []string) error {
	f, _ := flags(args)
	switch {
	case f['m']:
		fmt.Fprintln(hc.Stdout, runtime.GOARCH)
	default:
		fmt.Fprintln(hc.Stdout, map[string]string{"windows": "Windows_NT", "darwin": "Darwin", "linux": "Linux"}[runtime.GOOS])
	}
	return nil
}

// IsBuiltin reports whether the kube shell provides name itself (on systems without it).
func IsBuiltin(name string) bool {
	_, ok := builtins[name]
	return ok
}
