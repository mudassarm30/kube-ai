// Package ui is the small set of terminal interactions kube needs.
package ui

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// AssumeYes is set by --yes; destructive steps still require typing "yes" unless Force is set too.
var AssumeYes bool

var in = bufio.NewReader(os.Stdin)

func Ask(q string) string {
	resume := Pause()
	defer resume()
	fmt.Print(q)
	line, _ := in.ReadString('\n')
	return strings.TrimSpace(line)
}

// ConfirmYes asks a Y/n question that defaults to yes.
func ConfirmYes(q string) bool {
	if AssumeYes {
		return true
	}
	a := strings.ToLower(Ask(Bold(q) + Dim(" [Y/n] ")))
	return a == "" || a == "y" || a == "yes"
}

// Confirm asks a y/N question.
func Confirm(q string) bool {
	if AssumeYes {
		return true
	}
	a := strings.ToLower(Ask(Bold(q) + Dim(" [y/N] ")))
	return a == "y" || a == "yes"
}

// ConfirmDestructive requires the literal word "yes".
func ConfirmDestructive(q string) bool {
	return Ask(Bold(Red(q))+" Type "+Bold("yes")+" to continue: ") == "yes"
}

func Info(format string, a ...any) { Println(fmt.Sprintf(format, a...)) }
func Warn(format string, a ...any) {
	resume := Pause()
	fmt.Fprintln(os.Stderr, Amber("! ")+fmt.Sprintf(format, a...))
	resume()
}
