package ui

import (
	"fmt"
	"time"
)

// Spin shows an animated "thinking" line until the returned stop function is called.
// It prints nothing extra when output is not a terminal.
func Spin(msg string) (stop func()) {
	if !colorOn {
		fmt.Println(msg)
		return func() {}
	}
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	done := make(chan struct{})
	finished := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(finished)
		for i := 0; ; i++ {
			select {
			case <-done:
				fmt.Print("\r\x1b[2K")
				return
			case <-time.After(90 * time.Millisecond):
				fmt.Printf("\r%s %s %s", Brand(frames[i%len(frames)]), msg, Dim(fmt.Sprintf("%.0fs", time.Since(start).Seconds())))
			}
		}
	}()
	return func() { close(done); <-finished }
}
