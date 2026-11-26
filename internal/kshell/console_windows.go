//go:build windows

package kshell

import "golang.org/x/sys/windows"

// enableVT turns on ANSI escape handling in the Windows console (colours, line editing).
func enableVT() {
	for _, h := range []windows.Handle{windows.Stdout, windows.Stderr} {
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
		}
	}
	var in uint32
	if windows.GetConsoleMode(windows.Stdin, &in) == nil {
		_ = windows.SetConsoleMode(windows.Stdin, in|windows.ENABLE_VIRTUAL_TERMINAL_INPUT)
	}
	_ = windows.SetConsoleOutputCP(65001) // UTF-8
}
