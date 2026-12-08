package kshell

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/mudassarm30/kube-ai/internal/ui"
)

// The Kube Shell starts in prompt mode: a line is English for kube, and "!" runs a
// shell command. "!" alone switches to shell mode, where lines are shell commands
// (as in any shell) until "!" switches back.

type action int

const (
	askKube    action = iota // send the line to kube as a prompt
	runShell                 // run the line as a shell command
	toggleMode               // switch between prompt mode and shell mode
	showHelp                 // explain the modes
	nothing                  // empty line
)

// shellFirstWords start lines that run as commands even in prompt mode:
// nobody asks kube in English with these, and they must keep working.
var shellFirstWords = map[string]bool{"kube": true, "cd": true, "exit": true, "clear": true, "cls": true}

// route decides what a typed line does and returns the shell source or the prompt.
func route(line string, shellMode bool) (action, string) {
	s := strings.TrimSpace(line)
	switch {
	case s == "":
		return nothing, ""
	case s == "!":
		return toggleMode, ""
	case strings.HasPrefix(s, "!"):
		return runShell, strings.TrimSpace(s[1:])
	case shellMode:
		return runShell, s
	case s == "help" || s == "?" || s == "/help":
		return showHelp, ""
	case s == "quit" || s == "/exit" || s == "/quit":
		return runShell, "exit"
	}
	if first := strings.Fields(s)[0]; shellFirstWords[first] {
		return runShell, s
	}
	return askKube, s
}

// askScript is the shell line that sends a prompt to kube.
func askScript(prompt string) string {
	q, err := syntax.Quote(prompt, syntax.LangPOSIX)
	if err != nil { // a control character; drop it rather than fail
		q, _ = syntax.Quote(strings.Map(func(r rune) rune {
			if r < 0x20 {
				return ' '
			}
			return r
		}, prompt), syntax.LangPOSIX)
	}
	return "kube " + q
}

func modeHelp() {
	fmt.Println()
	fmt.Println("  " + ui.Bold("Prompt mode") + ui.Dim(" (the default): type what you want in plain English."))
	fmt.Printf("    %s  %s\n", ui.Brand(fmt.Sprintf("%-40s", "show me every pod that is not running")), ui.Dim("kube plans it and asks before it acts"))
	fmt.Printf("    %s  %s\n", ui.Brand(fmt.Sprintf("%-40s", "!kubectl get pods -A")), ui.Dim("! runs a shell command"))
	fmt.Printf("    %s  %s\n", ui.Brand(fmt.Sprintf("%-40s", "!")), ui.Dim("switch to shell mode (and back)"))
	fmt.Printf("    %s  %s\n", ui.Brand(fmt.Sprintf("%-40s", "kube install helm · cd · exit")), ui.Dim("these run as commands in either mode"))
	fmt.Println()
}
