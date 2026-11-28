package localmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

// Server is a running llama-server that kube started.
type Server struct {
	Kind  string `json:"kind"` // chat | embed
	Tier  string `json:"tier"`
	Model string `json:"model"`
	Port  int    `json:"port"`
	PID   int    `json:"pid"`
}

func (s Server) BaseURL() string { return fmt.Sprintf("http://127.0.0.1:%d/v1", s.Port) }

func stateFile(kind string) string { return filepath.Join(paths.Models(), "server-"+kind+".json") }

var ErrNotPulled = errors.New("the local model is not downloaded yet: run `kube model pull` (or `kube model pull medium`)")

// EnsureChat returns the running chat server for a tier, starting it if needed.
// An empty tier means the best tier that is installed.
func EnsureChat(tier string) (Server, error) {
	if tier == "" {
		for _, t := range []string{"medium", "small"} {
			if m, _ := Find(t); Installed(m) {
				tier = t
				break
			}
		}
		if tier == "" {
			tier = "small"
		}
	}
	m, ok := Find(tier)
	if !ok || m.Tier == "embed" {
		return Server{}, fmt.Errorf("unknown chat tier %q (small, medium)", tier)
	}
	return ensure("chat", m)
}

// EnsureEmbed returns the running embedding server, or ErrNotPulled.
func EnsureEmbed() (Server, error) {
	m, _ := Find("embed")
	return ensure("embed", m)
}

func ensure(kind string, m Model) (Server, error) {
	if !Installed(m) || ServerBinary() == "" {
		return Server{}, ErrNotPulled
	}
	if s, ok := running(kind); ok && s.Model == m.File {
		return s, nil
	}
	Stop(kind) // a different tier was running
	port, err := freePort()
	if err != nil {
		return Server{}, err
	}
	args := []string{"-m", ModelPath(m), "--host", "127.0.0.1", "--port", strconv.Itoa(port),
		"-c", strconv.Itoa(m.Context), "--no-webui"}
	if kind == "embed" {
		args = append(args, "--embedding", "--pooling", "cls", "-b", "512", "-ub", "512")
	} else {
		args = append(args, "--jinja")
	}
	bin := ServerBinary()
	logf, err := os.Create(filepath.Join(paths.Models(), "server-"+kind+".log"))
	if err != nil {
		return Server{}, err
	}
	defer logf.Close()
	cmd := exec.Command(bin, args...)
	cmd.Dir = filepath.Dir(bin) // its shared libraries sit next to it
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+filepath.Dir(bin), "DYLD_LIBRARY_PATH="+filepath.Dir(bin))
	cmd.Stdout, cmd.Stderr = logf, logf
	detach(cmd) // keeps running after this kube command ends, so the next prompt is fast
	task := ui.Start(map[string]string{"chat": "Waking the brain", "embed": "Waking the search model"}[kind])
	defer task.Done("")
	ui.Detail("%s %s", bin, strings.Join(args, " "))
	if err := cmd.Start(); err != nil {
		return Server{}, err
	}
	s := Server{Kind: kind, Tier: m.Tier, Model: m.File, Port: port, PID: cmd.Process.Pid}
	_ = cmd.Process.Release()
	b, _ := json.Marshal(s)
	_ = os.WriteFile(stateFile(kind), b, 0o600)
	if err := waitHealthy(s, 3*time.Minute); err != nil {
		Stop(kind)
		return Server{}, fmt.Errorf("local model did not start (see %s): %w", filepath.Join(paths.Models(), "server-"+kind+".log"), err)
	}
	return s, nil
}

func running(kind string) (Server, bool) {
	b, err := os.ReadFile(stateFile(kind))
	if err != nil {
		return Server{}, false
	}
	var s Server
	if json.Unmarshal(b, &s) != nil {
		return Server{}, false
	}
	return s, healthy(s)
}

// Status lists the servers that are up.
func Status() []Server {
	var out []Server
	for _, k := range []string{"chat", "embed"} {
		if s, ok := running(k); ok {
			out = append(out, s)
		}
	}
	return out
}

// Stop shuts a server down.
func Stop(kind string) {
	b, err := os.ReadFile(stateFile(kind))
	if err != nil {
		return
	}
	var s Server
	if json.Unmarshal(b, &s) == nil && s.PID > 0 {
		if p, err := os.FindProcess(s.PID); err == nil {
			_ = p.Kill()
		}
	}
	os.Remove(stateFile(kind))
}

func healthy(s Server) bool {
	c := http.Client{Timeout: time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/health", s.Port))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func waitHealthy(s Server, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if healthy(s) {
			return nil
		}
		if p, err := os.FindProcess(s.PID); err != nil || !alive(p) {
			return errors.New("the server exited")
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("timed out loading the model")
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// Embed returns one normalized vector per input, from the local embedding model.
func Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	s, err := EnsureEmbed()
	if err != nil {
		return nil, err
	}
	var out [][]float32
	for start := 0; start < len(inputs); start += 32 {
		end := min(start+32, len(inputs))
		body, _ := json.Marshal(map[string]any{"input": inputs[start:end], "model": s.Model})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.BaseURL()+"/embeddings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		var r struct {
			Data []struct {
				Embedding []float32 `json:"embedding"`
				Index     int       `json:"index"`
			} `json:"data"`
		}
		if resp.StatusCode != http.StatusOK {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			resp.Body.Close()
			return nil, fmt.Errorf("embedding server: %s: %s", resp.Status, bytes.TrimSpace(msg))
		}
		err = json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if len(r.Data) != end-start {
			return nil, fmt.Errorf("embedding server returned %d vectors for %d inputs", len(r.Data), end-start)
		}
		batch := make([][]float32, len(r.Data))
		for _, d := range r.Data {
			batch[d.Index] = normalize(d.Embedding)
		}
		out = append(out, batch...)
	}
	return out, nil
}

func normalize(v []float32) []float32 {
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	if n == 0 {
		return v
	}
	inv := float32(1 / sqrt(n))
	for i := range v {
		v[i] *= inv
	}
	return v
}

func sqrt(x float64) float64 {
	z := x
	for i := 0; i < 30; i++ {
		z -= (z*z - x) / (2 * z)
	}
	return z
}
