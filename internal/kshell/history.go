package kshell

import (
	"bufio"
	"os"
	"path/filepath"

	"github.com/mudassarm30/kube-ai/internal/paths"
)

const historyMax = 1000

// history is the line editor's history, persisted to ~/.kube-ai/history.
type history struct{ lines []string } // oldest first

func loadHistory() *history {
	h := &history{}
	f, err := os.Open(filepath.Join(paths.Home(), "history"))
	if err != nil {
		return h
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		h.lines = append(h.lines, sc.Text())
	}
	if len(h.lines) > historyMax {
		h.lines = h.lines[len(h.lines)-historyMax:]
	}
	return h
}

func (h *history) Add(entry string) {
	if entry == "" || (len(h.lines) > 0 && h.lines[len(h.lines)-1] == entry) {
		return
	}
	h.lines = append(h.lines, entry)
	if f, err := os.OpenFile(filepath.Join(paths.Home(), "history"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.WriteString(entry + "\n")
		f.Close()
	}
}

func (h *history) Len() int          { return len(h.lines) }
func (h *history) At(idx int) string { return h.lines[len(h.lines)-1-idx] }
