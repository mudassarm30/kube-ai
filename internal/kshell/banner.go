package kshell

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/mudassarm30/kube-ai/internal/config"
	"github.com/mudassarm30/kube-ai/internal/localmodel"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

var logo = []string{
	`██╗  ██╗██╗   ██╗██████╗ ███████╗`,
	`██║ ██╔╝██║   ██║██╔══██╗██╔════╝`,
	`█████╔╝ ██║   ██║██████╔╝█████╗  `,
	`██╔═██╗ ██║   ██║██╔══██╗██╔══╝  `,
	`██║  ██╗╚██████╔╝██████╔╝███████╗`,
	`╚═╝  ╚═╝ ╚═════╝ ╚═════╝ ╚══════╝`,
}

// gradient stops: sky blue → teal → violet
var stops = [][3]float64{{56, 189, 248}, {45, 212, 191}, {167, 139, 250}}

func gradientAt(t float64) (int, int, int) {
	seg := t * float64(len(stops)-1)
	i := int(seg)
	if i >= len(stops)-1 {
		i, seg = len(stops)-2, float64(len(stops)-1)
	}
	f := seg - float64(i)
	a, b := stops[i], stops[i+1]
	return int(a[0] + (b[0]-a[0])*f), int(a[1] + (b[1]-a[1])*f), int(a[2] + (b[2]-a[2])*f)
}

func xterm256(r, g, b int) string {
	q := func(v int) int { return (v*5 + 127) / 255 }
	return fmt.Sprintf("38;5;%d", 16+36*q(r)+6*q(g)+q(b))
}

func paintLogo() string {
	var out strings.Builder
	width := len([]rune(logo[0]))
	for row, line := range logo {
		out.WriteString("  ")
		for col, ch := range []rune(line) {
			// a diagonal gradient across the letters
			t := (float64(col) + float64(row)*1.5) / (float64(width) + float64(len(logo))*1.5)
			r, g, b := gradientAt(t)
			out.WriteString(ui.RGB(r, g, b, string(ch), xterm256(r, g, b)))
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// fancy reports whether the terminal can draw the shell's symbols.
func fancy() bool {
	if os.Getenv("KUBE_ASCII") != "" {
		return false
	}
	// the legacy Windows console's fonts lack some symbols; Windows Terminal has them
	return runtime.GOOS != "windows" || os.Getenv("WT_SESSION") != ""
}

func sym(fancySym, plain string) string {
	if fancy() {
		return fancySym
	}
	return plain
}

func banner() {
	fmt.Println()
	if ui.ColorOn() {
		fmt.Print(paintLogo())
	} else {
		fmt.Println("  " + strings.Join(logo, "\n  "))
	}
	fmt.Println()
	fmt.Println("  " + ui.Bold(ui.Teal("Kubernetes, in plain English.")) + "  " + ui.Dim("kube "+displayVersion()))
	fmt.Println("  " + ui.Dim("Ask for anything. kube learns each tool the moment you need it, plans it, and asks before it acts."))
	fmt.Println()
	fmt.Println("  " + statusLine())
	fmt.Println()
	offerBrain()
	welcome := filepath.Join(paths.Home(), ".welcomed")
	if _, err := os.Stat(welcome); err != nil {
		firstRun()
		_ = os.WriteFile(welcome, []byte(Version+"\n"), 0o644)
	} else {
		fmt.Println("  " + ui.Dim("Just type what you want, e.g. ") + ui.Brand("show me every pod that is not running"))
		fmt.Println("  " + ui.Brand("!") + ui.Dim("<command> runs a command  ·  ") + ui.Brand("!") + ui.Dim(" alone switches to shell mode  ·  help  ·  exit"))
		fmt.Println()
	}
}

// offerBrain downloads kube's brain after installation, the first time the shell
// opens without one. It is asked once; `kube model pull` gets it any time later.
func offerBrain() {
	cfg, _ := config.Load()
	if cfg == nil || cfg.Model.Provider != config.ProviderAuto {
		return
	}
	if _, ok := localmodel.HasBrain(); ok {
		return
	}
	asked := filepath.Join(paths.Home(), ".brain-offered")
	if _, err := os.Stat(asked); err == nil {
		return
	}
	_ = os.WriteFile(asked, nil, 0o644)
	m, _ := localmodel.Find("small")
	fmt.Println("  " + ui.Bold("One more step: kube's brain."))
	fmt.Println("  " + ui.Dim(fmt.Sprintf("A small language model that runs on this computer, offline (about %.1f GB, downloaded once).", float64(m.Size)/(1<<30))))
	fmt.Println("  " + ui.Dim("You can instead use a hosted model later with: kube model use anthropic"))
	a := strings.ToLower(ui.Ask("  " + ui.Bold("Download it now?") + ui.Dim(" [Y/n] ")))
	if a != "" && a != "y" && a != "yes" {
		fmt.Println("  " + ui.Dim("Skipped. Run `kube model pull` whenever you like."))
		fmt.Println()
		return
	}
	if err := localmodel.Pull("small"); err != nil {
		ui.Warn("brain download stopped: %v. Run `kube model pull` to resume.", err)
		return
	}
	if err := localmodel.Pull("embed"); err != nil {
		ui.Warn("search model: %v", err)
	}
	fmt.Println()
}

func firstRun() {
	fmt.Println("  " + ui.Bold("Welcome! A few things to try:"))
	tips := [][2]string{
		{`create a local test cluster`, "kube installs what it needs, then plans it"},
		{`deploy nginx with 3 replicas`, "every plan is shown before anything runs"},
		{`why is my pod crashing`, "reads logs and events for you"},
		{`!kubectl get pods -A`, "! runs a command; ! alone switches to shell mode"},
		{`kube search rolling update`, "look things up in what kube has learned"},
	}
	for _, t := range tips {
		fmt.Printf("    %s  %s\n", ui.Brand(fmt.Sprintf("%-38s", t[0])), ui.Dim(t[1]))
	}
	fmt.Println()
	fmt.Println("  " + ui.Dim("Just type in English: no kube \"...\" needed. Commands start with ! (!ls, !cat x | grep y); cd, kube and exit work as they are."))
	fmt.Println()
}

// statusLine summarizes the brain, what kube has learned, and the current cluster.
// displayVersion is kube's version as the banner shows it: "v0.1.5", or "dev" for a local build.
func displayVersion() string {
	v := strings.TrimSpace(Version)
	if v == "" || v == "dev" || strings.HasPrefix(v, "v") || !strings.ContainsAny(v[:1], "0123456789") {
		return v
	}
	return "v" + v
}

func statusLine() string {
	dot := sym("●", "*")
	var parts []string

	cfg, _ := config.Load()
	switch {
	case cfg != nil && cfg.Model.Provider != "" && cfg.Model.Provider != config.ProviderLocal && cfg.Model.Provider != config.ProviderNone:
		name := cfg.Model.Provider
		if cfg.Model.Model != "" {
			name += "/" + cfg.Model.Model
		}
		parts = append(parts, ui.Green(dot)+" brain "+ui.Bold(name))
	case cfg != nil && cfg.Model.Provider == config.ProviderNone:
		parts = append(parts, ui.Amber(dot)+" brain "+ui.Dim("off"))
	default:
		if tier, ok := localmodel.HasBrain(); ok {
			parts = append(parts, ui.Green(dot)+" brain "+ui.Bold("built-in "+tier))
		} else {
			parts = append(parts, ui.Amber(dot)+" brain "+ui.Dim("not installed")+ui.Dim(" (kube model pull)"))
		}
	}

	learned := 0
	if lf, err := lock.Load(); err == nil {
		for _, t := range lf.Tools {
			if t.Bundle != "" {
				learned++
			}
		}
	}
	tools := fmt.Sprintf("%d tools learned", learned)
	if learned == 1 {
		tools = "1 tool learned"
	}
	parts = append(parts, ui.Blue(dot)+" "+tools)

	if c := kubeContext(); c != "" {
		parts = append(parts, ui.Teal(dot)+" cluster "+ui.Bold(c))
	} else {
		parts = append(parts, ui.Dim(dot+" no cluster yet"))
	}
	return strings.Join(parts, ui.Dim("   "))
}

var currentCtxRe = regexp.MustCompile(`(?m)^current-context:\s*"?([^"\r\n]+?)"?\s*$`)

// kubeContext reads the current context from the kubeconfig, without running kubectl.
func kubeContext() string {
	files := filepath.SplitList(os.Getenv("KUBECONFIG"))
	if len(files) == 0 || files[0] == "" {
		if h, err := os.UserHomeDir(); err == nil {
			files = []string{filepath.Join(h, ".kube", "config")}
		}
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if m := currentCtxRe.FindSubmatch(b); m != nil {
			return string(m[1])
		}
	}
	return ""
}

// prompt draws:  ⎈ kube · <cluster>  <dir> ❯   (in shell mode the arrow is a $)
func prompt(dir string, lastOK, shellMode bool) string {
	home, _ := os.UserHomeDir()
	if home != "" && strings.HasPrefix(dir, home) {
		dir = "~" + strings.TrimPrefix(dir, home)
	}
	var b strings.Builder
	b.WriteString(ui.Bold(ui.Brand(sym("⎈ kube", "kube"))))
	if c := kubeContext(); c != "" {
		b.WriteString(ui.Dim(" · ") + ui.Teal(c))
	}
	b.WriteString("  " + ui.Blue(filepath.ToSlash(dir)) + " ")
	arrow := sym("❯", ">")
	if shellMode {
		arrow = "$"
	}
	if lastOK {
		b.WriteString(ui.Green(arrow))
	} else {
		b.WriteString(ui.Red(arrow))
	}
	b.WriteString(" ")
	return b.String()
}
