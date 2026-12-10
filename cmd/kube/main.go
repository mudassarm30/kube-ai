// kube: a terminal that speaks Kubernetes in English.
//
//	kube                      start the kube shell (your normal shell, with kube on PATH)
//	kube "<prompt>"           plan and run anything Kubernetes from English
//	kube install <tool>[@v]   install a tool and its knowledge bundle, same version
package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/mudassarm30/kube-ai/internal/agent"
	"github.com/mudassarm30/kube-ai/internal/bundle"
	"github.com/mudassarm30/kube-ai/internal/config"
	"github.com/mudassarm30/kube-ai/internal/install"
	"github.com/mudassarm30/kube-ai/internal/kshell"
	"github.com/mudassarm30/kube-ai/internal/learn"
	"github.com/mudassarm30/kube-ai/internal/llm"
	"github.com/mudassarm30/kube-ai/internal/localmodel"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/okfindex"
	"github.com/mudassarm30/kube-ai/internal/osshell"
	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

var version = "0.1.0-dev"

const usage = `kube %s — Kubernetes in English

Usage:
  kube                              start the Kube Shell: type in English, !<command> runs a command
  kube shell --system               start your system shell with kube on PATH instead
  kube "<prompt>"                   plan and run a task, e.g. kube "install kubeadm"
  kube install <tool>[@version]     install a tool + its knowledge bundle (%s)
  kube tools                        installed tools, versions and bundles (reports drift)
  kube search <words>               search installed bundles (no model needed)
  kube bundle build <tool>          rebuild a tool's bundle from its binary and docs
  kube bundle learn <tool>          have the brain write task skills into a tool's bundle
  kube bundle list                  list bundles on disk
  kube model                        which brain answers prompts (built-in or a provider)
  kube model list                   the built-in brain's model tiers and what is installed
  kube model pull [small|medium|large]  download a brain tier (large: 4.7 GB, the best plans)
  kube model use anthropic --model haiku|sonnet|opus
  kube model use openai|gemini|groq|openrouter|deepseek|mistral|xai|together|ollama|lmstudio --model M
  kube model use openai --base-url URL --model M    any other OpenAI-compatible API
  kube model use auto|none                          the built-in brain, or no brain
  kube model key                                    store the API key for the provider in use
  kube model stop                   stop the built-in brain's background server
  kube init                         create ~/.kube-ai and adopt tools already on PATH
  kube trust [add|remove <host>]    hosts kube may download tools from (beyond its built-in list)
  kube verbose on|off               show every detail, or just the status line (default)
  kube version

Flags:
  -y, --yes      do not ask before non-destructive steps
  --dry-run      show the plan, run nothing
  --no-docs      build bundles from --help only (offline)
  -v, --verbose  show every detail for this command (kube verbose on|off to keep it)

Data folder: %s
`

func main() {
	reexecUnderWinpty(os.Args[1:]) // Git Bash / tmux on Windows: run under winpty
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "kube:", err)
		os.Exit(1)
	}
}

func run(argv []string) error {
	opt := agent.Options{WithDocs: true}
	var args []string
	flags := map[string]string{}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-y" || a == "--yes":
			ui.AssumeYes = true
		case a == "-v" || a == "--verbose":
			opt.Verbose = true
			ui.Verbose = true
		case a == "--dry-run":
			opt.DryRun = true
		case a == "--no-docs":
			opt.WithDocs = false
		case a == "-h" || a == "--help":
			args = append([]string{"help"}, args...)
		case strings.HasPrefix(a, "--") && strings.Contains(a, "="):
			k, v, _ := strings.Cut(strings.TrimPrefix(a, "--"), "=")
			flags[k] = v
		case a == "--system":
			args = append(args, a)
		case a == "--cd" && i+1 < len(argv):
			// used by "Open Kube Shell here" in file managers
			if err := os.Chdir(argv[i+1]); err != nil {
				return err
			}
			i++
		case (a == "--model" || a == "--base-url" || a == "--key-env") && i+1 < len(argv):
			flags[strings.TrimPrefix(a, "--")] = argv[i+1]
			i++
		default:
			args = append(args, a)
		}
	}
	if err := paths.Ensure(); err != nil {
		return err
	}
	if cfg, err := config.Load(); err == nil && cfg.Verbose {
		ui.Verbose = true
	}
	agent.Version = version
	if len(args) == 0 {
		return shell()
	}

	switch args[0] {
	case "help":
		fmt.Printf(usage, version, strings.Join(install.Names(), ", "), paths.Home())
		return nil
	case "version":
		fmt.Printf("kube %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "shell":
		if len(args) > 1 && args[1] == "--system" {
			return osshell.System().Interactive()
		}
		return shell()
	case "init":
		found := install.Adopt()
		ui.Info("kube is ready in %s. It has no Kubernetes knowledge yet: it learns each tool the first time a prompt needs it.", paths.Home())
		if len(found) > 0 {
			ui.Info("found on PATH (recorded, not learned yet): %s", strings.Join(found, ", "))
		}
		return nil
	case "install":
		if len(args) < 2 {
			return fmt.Errorf("usage: kube install <tool>[@version]  (tools: %s)", strings.Join(install.Names(), ", "))
		}
		for _, spec := range args[1:] {
			if err := install.Install(spec, opt.WithDocs); err != nil {
				return err
			}
		}
		return nil
	case "tools":
		return tools()
	case "trust":
		return trustCmd(args[1:])
	case "verbose":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if len(args) > 1 {
			cfg.Verbose = args[1] == "on" || args[1] == "true" || args[1] == "1"
			if err := cfg.Save(); err != nil {
				return err
			}
		}
		ui.Info("verbose output is %s %s", ui.Bold(map[bool]string{true: "on", false: "off"}[cfg.Verbose]),
			ui.Dim("(kube verbose on|off; -v for one command)"))
		return nil
	case "search":
		return searchCmd(strings.Join(args[1:], " "))
	case "bundle":
		return bundleCmd(args[1:], opt.WithDocs)
	case "model":
		return modelCmd(args[1:], flags)
	}
	// Anything else is English: `kube install kubeadm` above is the subcommand,
	// `kube "install kubeadm"` (one quoted argument) arrives here and still works.
	return agent.Run(strings.Join(args, " "), opt)
}

func shell() error {
	kshell.Version = version
	sh := osshell.Detect()
	if sh.Name != "kube" {
		ui.Info("kube shell (%s). Ask in English with: kube \"<what you want>\". Type exit to leave.\n", sh.Name)
	}
	return sh.Interactive()
}

func tools() error {
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	if len(lf.Tools) == 0 {
		ui.Info("No tools yet. Try: kube install kubectl")
		return nil
	}
	fmt.Printf("%-10s %-12s %-10s %-26s %s\n", "TOOL", "VERSION", "SOURCE", "BUNDLE", "PATH")
	for _, t := range lf.Sorted() {
		fmt.Printf("%-10s %-12s %-10s %-26s %s\n", t.Name, t.Version, t.Source, t.Bundle, t.Path)
	}
	for _, d := range install.Drift() {
		ui.Warn("drift: %s", d)
	}
	return nil
}

func searchCmd(q string) error {
	if q == "" {
		return fmt.Errorf("usage: kube search <words>")
	}
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	start := time.Now()
	indexes := agent.Indexes(lf)
	hits := okfindex.Search(indexes, q, okfindex.Options{K: 10, QueryVec: agent.QueryVector(indexes, q)})
	if len(hits) == 0 {
		ui.Info("nothing found for %q", q)
	}
	for _, h := range hits {
		ui.Info("%s %s  %s", ui.Brand("•"), ui.Bold(h.Doc.Title), ui.Dim(clip(h.Doc.Description, 70)))
		ui.Detail("  %.2f %s  %s", h.Score, h.Doc.Type, h.FilePath())
	}
	ui.Detail("%d bundles searched in %s", len(indexes), time.Since(start).Round(time.Millisecond))
	return nil
}

func bundleCmd(args []string, withDocs bool) error {
	if len(args) == 0 || args[0] == "list" {
		for _, b := range bundle.Installed() {
			fmt.Println(b)
		}
		return nil
	}
	if args[0] == "learn" && len(args) > 1 {
		lf, err := lock.Load()
		if err != nil {
			return err
		}
		t, ok := lf.Tools[args[1]]
		if !ok || t.Bundle == "" {
			return fmt.Errorf("%s has no bundle yet; run kube install %s", args[1], args[1])
		}
		if learn.Model() == nil {
			return fmt.Errorf("no brain available to write skills (kube model pull, or kube model use anthropic)")
		}
		n, err := learn.Distill(t.Bundle, nil)
		if err != nil {
			return err
		}
		if _, err := install.IndexBundle(t.Bundle); err != nil {
			return err
		}
		ui.Success("Wrote %d skills for %s", n, t.Name)
		return nil
	}
	if args[0] != "build" || len(args) < 2 {
		return fmt.Errorf("usage: kube bundle build <tool> | kube bundle learn <tool> | kube bundle list")
	}
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	if _, ok := lf.Tools[args[1]]; !ok {
		return fmt.Errorf("%s is not installed; run kube install %s", args[1], args[1])
	}
	return install.Relearn(args[1], withDocs)
}

func modelCmd(args []string, flags map[string]string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "show" {
		m := cfg.Model
		p, perr := llm.New(cfg)
		switch {
		case perr == nil:
			ui.Info("brain:    %s", p.Name())
		case errors.Is(perr, llm.ErrNoModel):
			ui.Info("brain:    none (run `kube model pull`, or `kube model use anthropic`)")
		default:
			ui.Info("brain:    unavailable: %v", perr)
		}
		ui.Info("provider: %s", map[bool]string{true: "auto (built-in brain)", false: m.Provider}[m.Provider == ""])
		if m.Model != "" {
			ui.Info("model:    %s", m.Model)
		}
		if m.BaseURL != "" {
			ui.Info("base url: %s", m.BaseURL)
		}
		key := "not set"
		if cfg.APIKey() != "" {
			key = "set"
		}
		ui.Info("api key:  %s", key)
		if perr == nil && p.Remote() {
			ui.Info("note:     prompts, command output and cluster details are sent to this provider (credentials are redacted first)")
		}
		return nil
	}
	switch args[0] {
	case "list":
		for _, m := range localmodel.Models {
			state := "not installed"
			if localmodel.Installed(m) {
				state = "installed: " + localmodel.ModelPath(m)
			}
			ui.Info("%-7s %-46s %8s  %s\n        %s", m.Tier, m.File, fmt.Sprintf("%.1f GB", float64(m.Size)/(1<<30)), m.Note, state)
		}
		if localmodel.ServerBinary() == "" {
			ui.Info("runtime: not installed")
		} else {
			ui.Info("runtime: %s", localmodel.ServerBinary())
		}
		for _, s := range localmodel.Status() {
			ui.Info("running: %s (%s) on port %d, pid %d", s.Kind, s.Tier, s.Port, s.PID)
		}
		return nil
	case "pull":
		tier := "small"
		if len(args) > 1 {
			tier = args[1]
		}
		if err := localmodel.Pull(tier); err != nil {
			return err
		}
		if tier != "embed" {
			if err := localmodel.Pull("embed"); err != nil {
				ui.Warn("search model: %v (search still works without it)", err)
			}
		}
		ui.Detail("prompts use the built-in brain unless you choose a provider with `kube model use`")
		return nil
	case "stop":
		localmodel.Stop("chat")
		localmodel.Stop("embed")
		ui.Info("stopped")
		return nil
	case "set", "use":
		if len(args) < 2 {
			return fmt.Errorf("usage: kube model use local|anthropic|openai|none [--model M] [--base-url URL] [--key-env VAR]")
		}
		p := args[1]
		chosen := strings.ToLower(p)
		if p == "auto" || p == "builtin" || p == "brain" {
			p = config.ProviderAuto
		}
		baseURL, keyEnv := flags["base-url"], flags["key-env"]
		preset, isPreset := llm.Presets[strings.ToLower(p)]
		if isPreset { // openai, gemini, groq, ollama, ...: an OpenAI-compatible API at a known address
			if baseURL == "" {
				baseURL = preset.BaseURL
			}
			if keyEnv == "" {
				keyEnv = preset.KeyEnv
			}
			if flags["model"] == "" {
				return fmt.Errorf("--model is required, e.g. kube model use %s --model %s", strings.ToLower(p), preset.Example)
			}
			p = config.ProviderOpenAI
		}
		if p != config.ProviderAuto && p != config.ProviderLocal && p != config.ProviderNone && p != config.ProviderAnthropic && p != config.ProviderOpenAI {
			return fmt.Errorf("unknown provider %q (built in: auto, anthropic, none; OpenAI-compatible: %s, or openai --base-url URL)",
				p, strings.Join(llm.PresetNames(), ", "))
		}
		model := flags["model"]
		if p == config.ProviderAnthropic {
			model = llm.ResolveAnthropicModel(model) // haiku, sonnet, opus
		}
		cfg.Model = config.Model{Provider: p, Model: model, BaseURL: baseURL, KeyEnv: keyEnv}
		if p == config.ProviderAnthropic && cfg.Model.KeyEnv == "" {
			cfg.Model.KeyEnv = "ANTHROPIC_API_KEY"
		}
		if p == config.ProviderOpenAI && cfg.Model.Model == "" {
			return fmt.Errorf("--model is required for openai-compatible endpoints (e.g. qwen2.5-coder:7b on Ollama)")
		}
		if err := cfg.Save(); err != nil {
			return err
		}
		if p == config.ProviderLocal || p == config.ProviderAuto {
			if _, ok := localmodel.HasBrain(); !ok {
				ui.Info("the built-in brain is not installed yet: run `kube model pull`")
			}
		}
		if chosen == "auto" || chosen == "builtin" || chosen == "brain" {
			chosen = "auto (built-in brain)"
		}
		ui.Info("brain set to %s", chosen)
		if p == config.ProviderOpenAI || p == config.ProviderAnthropic {
			ui.Info("model:  %s", cfg.Model.Model)
			if cfg.Model.BaseURL != "" {
				ui.Info("at:     %s", cfg.Model.BaseURL)
			}
		}
		if (p == config.ProviderAnthropic || cfg.Model.KeyEnv != "") && cfg.APIKey() == "" {
			ui.Info("now give it a key: export %s=..., or run `kube model key`", cfg.Model.KeyEnv)
		}
		return nil
	case "key":
		if cfg.KeyName() == "" {
			return errors.New("choose a provider first, e.g. kube model use anthropic --model haiku")
		}
		fmt.Printf("API key for %s (hidden): ", cfg.KeyName())
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return err
		}
		f, err := cfg.SaveAPIKey(string(b))
		if err != nil {
			return err
		}
		ui.Info("stored in %s (readable only by you; sent only to %s)", f, cfg.KeyName())
		return nil
	}
	return fmt.Errorf("unknown model command %q", args[0])
}

// clip shortens s to n characters on a word boundary.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return cut + "…"
}

func trustCmd(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) >= 2 {
		host := strings.ToLower(strings.TrimSpace(args[1]))
		host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
		host = strings.SplitN(host, "/", 2)[0]
		if host == "" || strings.ContainsAny(host, " *") {
			return fmt.Errorf("give an exact host name, e.g. kube trust add download.docker.com")
		}
		var keep []string
		for _, h := range cfg.TrustedHosts {
			if h != host {
				keep = append(keep, h)
			}
		}
		switch args[0] {
		case "add":
			keep = append(keep, host)
			ui.Success("kube may now download tools from %s %s", ui.Bold(host), ui.Dim("(still https only, with a published checksum, and you confirm each install)"))
		case "remove", "rm":
			ui.Success("%s removed", host)
		default:
			return fmt.Errorf("usage: kube trust add|remove <host>")
		}
		cfg.TrustedHosts = keep
		return cfg.Save()
	}
	ui.Info("%s", ui.Dim("kube downloads tools only over https, from these hosts, with a published checksum:"))
	for _, h := range install.TrustedHosts {
		ui.Info("  %s %s", h, ui.Dim("(built in)"))
	}
	for _, h := range cfg.TrustedHosts {
		ui.Info("  %s %s", h, ui.Dim("(added by you)"))
	}
	ui.Info("%s", ui.Dim("Add one: kube trust add <host>   Remove: kube trust remove <host>"))
	return nil
}
