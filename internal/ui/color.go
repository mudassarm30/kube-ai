package ui

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

// Colours follow the NO_COLOR convention and turn off when output is not a terminal.
var colorOn = os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && term.IsTerminal(int(os.Stdout.Fd()))

// TrueColor reports 24-bit colour support (Windows Terminal, iTerm2, most modern Linux terminals).
var TrueColor = colorOn && (os.Getenv("COLORTERM") == "truecolor" || os.Getenv("COLORTERM") == "24bit" ||
	os.Getenv("WT_SESSION") != "" || os.Getenv("TERM_PROGRAM") == "iTerm.app" || os.Getenv("TERM_PROGRAM") == "WezTerm" ||
	os.Getenv("TERM_PROGRAM") == "vscode")

func ColorOn() bool { return colorOn }

func wrap(code, s string) string {
	if !colorOn {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// The kube palette: ocean blue to teal, with green / amber / red for risk.
func Brand(s string) string { return RGB(56, 189, 248, s, "38;5;45") }
func Teal(s string) string  { return RGB(45, 212, 191, s, "38;5;43") }
func Green(s string) string { return RGB(74, 222, 128, s, "38;5;114") }
func Amber(s string) string { return RGB(251, 191, 36, s, "38;5;214") }
func Red(s string) string   { return RGB(248, 113, 113, s, "38;5;203") }
func Blue(s string) string  { return RGB(96, 165, 250, s, "38;5;75") }
func Dim(s string) string   { return wrap("2", s) }
func Bold(s string) string  { return wrap("1", s) }

// RGB colours s in 24-bit colour, or with the 256-colour fallback code.
func RGB(r, g, b int, s, fallback string) string {
	if !colorOn {
		return s
	}
	if TrueColor {
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", r, g, b, s)
	}
	return "\x1b[" + fallback + "m" + s + "\x1b[0m"
}

// Risk colours a risk label.
func Risk(r string) string {
	switch r {
	case "read":
		return Green("[" + r + "]")
	case "change":
		return Amber("[" + r + "]")
	default:
		return Bold(Red("[" + r + "]"))
	}
}

// Command formats a shell command line the way the Kube Shell shows it.
func Command(c string) string { return Teal("❯ ") + Bold(c) }

func Success(format string, a ...any) { fmt.Println(Green("✓ ") + fmt.Sprintf(format, a...)) }
func Step(format string, a ...any)    { fmt.Println(Brand("→ ") + fmt.Sprintf(format, a...)) }
func Note(format string, a ...any)    { fmt.Println(Dim(fmt.Sprintf(format, a...))) }

// Plain strips nothing; kept so callers can build strings uniformly.
func Plain(s string) string { return strings.TrimSpace(s) }
