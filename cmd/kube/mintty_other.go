//go:build !windows

package main

// reexecUnderWinpty is only needed on Windows (see mintty_windows.go).
func reexecUnderWinpty([]string) bool { return false }
