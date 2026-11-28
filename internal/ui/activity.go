package ui

// Activity: how kube reports work in progress. By default there is one live status
// line (an animated glyph, what kube is doing, and for how long) that turns into a
// single "✓ result" line when the work is done. Verbose mode keeps that line and also
// prints every detail: URLs, checksums, file paths, docs fetched, timings.

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Verbose is set by -v/--verbose, KUBE_VERBOSE=1 or `kube verbose on`.
var Verbose = os.Getenv("KUBE_VERBOSE") != "" && os.Getenv("KUBE_VERBOSE") != "0"

type Task struct {
	title  string
	status string
	start  time.Time
}

var (
	mu      sync.Mutex
	stack   []*Task
	drawn   bool // the status line is on screen
	paused  bool
	ticking bool
	frame   int
)

func frames() []string {
	if fancyGlyphs() {
		return []string{"·", "✢", "✳", "✶", "✻", "✽", "✻", "✶", "✳", "✢"}
	}
	return []string{"|", "/", "-", "\\"}
}

func fancyGlyphs() bool {
	return os.Getenv("KUBE_ASCII") == "" && (runtime.GOOS != "windows" || os.Getenv("WT_SESSION") != "")
}

// Start shows "<title>…" on the status line until Done or Fail.
func Start(title string) *Task {
	t := &Task{title: title, start: time.Now()}
	mu.Lock()
	defer mu.Unlock()
	stack = append(stack, t)
	if !colorOn {
		if Verbose {
			fmt.Println("→ " + title)
		}
		return t
	}
	if !ticking {
		ticking = true
		go tick()
	}
	draw()
	return t
}

// Status sets the short detail after the title, e.g. "downloading · 42%".
func (t *Task) Status(format string, a ...any) {
	mu.Lock()
	t.status = fmt.Sprintf(format, a...)
	if colorOn {
		draw()
	}
	mu.Unlock()
}

// Done ends the task with a "✓ <result>" line; an empty format ends it silently.
func (t *Task) Done(format string, a ...any) {
	t.end()
	if format != "" {
		line := Green("✓") + " " + fmt.Sprintf(format, a...)
		if Verbose {
			line += Dim(fmt.Sprintf("  %.1fs", time.Since(t.start).Seconds()))
		}
		Println(line)
	}
}

// Fail ends the task with a "✗ <title>: <err>" line.
func (t *Task) Fail(err error) {
	t.end()
	Println(Red("✗") + " " + t.title + ": " + err.Error())
}

// Elapsed is how long the task has run.
func (t *Task) Elapsed() time.Duration { return time.Since(t.start) }

func (t *Task) end() {
	mu.Lock()
	defer mu.Unlock()
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] == t {
			stack = append(stack[:i], stack[i+1:]...)
			break
		}
	}
	clearLine()
	if len(stack) > 0 {
		draw()
	}
}

func tick() {
	for {
		time.Sleep(100 * time.Millisecond)
		mu.Lock()
		if len(stack) == 0 {
			clearLine()
			ticking = false
			mu.Unlock()
			return
		}
		frame++
		draw()
		mu.Unlock()
	}
}

// draw renders the innermost task. Caller holds mu.
func draw() {
	if !colorOn || paused || len(stack) == 0 {
		return
	}
	t := stack[len(stack)-1]
	f := frames()
	line := Brand(f[frame%len(f)]) + " " + t.title + "…"
	if t.status != "" {
		line += Dim(" " + t.status)
	}
	if el := time.Since(stack[0].start); el > 2*time.Second {
		line += Dim(fmt.Sprintf("  %ds", int(el.Seconds())))
	}
	fmt.Print("\r\x1b[2K" + line)
	drawn = true
}

func clearLine() {
	if drawn {
		fmt.Print("\r\x1b[2K")
		drawn = false
	}
}

// Println prints a line above the status line, which is then redrawn.
func Println(s string) {
	mu.Lock()
	defer mu.Unlock()
	clearLine()
	fmt.Println(s)
	draw()
}

// Detail prints only in verbose mode: the technical trail behind a result.
func Detail(format string, a ...any) {
	if Verbose {
		Println(Dim("  " + strings.TrimRight(fmt.Sprintf(format, a...), "\n")))
	}
}

// Pause hides the status line while kube asks a question; the returned func resumes it.
func Pause() func() {
	mu.Lock()
	clearLine()
	paused = true
	mu.Unlock()
	return func() {
		mu.Lock()
		paused = false
		draw()
		mu.Unlock()
	}
}
