package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/check"
	"github.com/mudassarm30/kube-ai/internal/install"
	"github.com/mudassarm30/kube-ai/internal/lessons"
	"github.com/mudassarm30/kube-ai/internal/llm"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/okfindex"
	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

var kubeInstallRe = regexp.MustCompile(`^\s*kube\s+install\s+([a-z0-9-]+)`)

var pagerRe = regexp.MustCompile(`\s*\|\s*(less|more)(\s+-\w+)*\s*$`)

// dropPagers removes a trailing "| less" or "| more": kube captures output, and a pager would wait forever.
func dropPagers(p *Plan) *Plan {
	for i := range p.Steps {
		p.Steps[i].Command = pagerRe.ReplaceAllString(p.Steps[i].Command, "")
	}
	return p
}

// dropLearnedInstalls removes "kube install X" steps for tools kube has already learned.
func dropLearnedInstalls(p *Plan, lf *lock.File) *Plan {
	var keep []Step
	for _, s := range p.Steps {
		if m := kubeInstallRe.FindStringSubmatch(s.Command); m != nil {
			if t, ok := lf.Tools[m[1]]; ok && t.Bundle != "" {
				ui.Detail("dropped %q: %s is already learned", s.Command, m[1])
				continue
			}
		}
		keep = append(keep, s)
	}
	p.Steps = keep
	return dropPagers(p)
}

const maxRepairs = 2

// checkAndRepair validates the plan against the bundles and, when a command uses a
// subcommand or flag the tool does not have, asks the brain to fix it with the
// tool's own help page and the matching docs in front of it. Each fix becomes a lesson.
func checkAndRepair(ctx context.Context, model llm.Provider, plan *Plan, prompt, system string,
	lf *lock.File, inv *Inventory, indexes []*okfindex.Index, think *ui.Task) (*Plan, []Issue) {
	if joinStdin(plan) {
		ui.Detail("kube joined a step that reads stdin to the step that writes it")
	}
	if fixed := inv.Fix(plan, prompt); fixed != nil {
		ui.Detail("kube corrected the plan itself: %s", fixed.Explanation)
		plan = fixed
	}
	issues := append(append(Validate(plan, lf), inv.Check(plan)...), missingFiles(plan)...)
	if len(issues) == 0 {
		return plan, nil
	}
	original := issues
	for attempt := 1; attempt <= maxRepairs && len(issues) > 0; attempt++ {
		for _, is := range issues {
			ui.Detail("checker: %s", is)
		}
		switch issues[0].Tool {
		case clusterTool:
			think.Status("checking the plan against the cluster")
		case fileTool:
			think.Status("checking the files the plan reads")
		default:
			think.Status("checking the plan against %s's docs", issues[0].Tool)
		}
		fixed, err := askForFix(ctx, model, system, prompt, plan, issueText(issues), issueKnowledge(issues, prompt, indexes))
		if err != nil {
			ui.Detail("repair failed: %v", err)
			break
		}
		plan = dropLearnedInstalls(fixed, lf)
		tidyPlan(plan, prompt)
		joinStdin(plan)
		if f := inv.Fix(plan, prompt); f != nil {
			plan = f
		}
		issues = append(append(Validate(plan, lf), inv.Check(plan)...), missingFiles(plan)...)
	}
	if len(issues) == 0 {
		for _, is := range original {
			if is.Tool == clusterTool || is.Tool == fileTool {
				continue // about this cluster's objects or local files, not the tool: not a lesson
			}
			record(lf, is.Tool, lessons.Lesson{
				Title: fmt.Sprintf("%s %s", is.Command, is.Problem),
				Asked: prompt,
				Wrong: fmt.Sprintf("`%s` %s. Its --help lists: %s", is.Command, is.Problem, is.Valid),
				Works: planCommands(plan),
			})
		}
	}
	return plan, issues
}

// Issue is a checker finding.
type Issue = check.Issue

// Validate checks a plan's commands against the learned bundles.
func Validate(p *Plan, lf *lock.File) []Issue {
	var cmds []string
	for _, s := range p.Steps {
		cmds = append(cmds, s.Command)
	}
	return check.Commands(cmds, lf)
}

func issueText(issues []Issue) string {
	var b strings.Builder
	for _, is := range issues {
		if is.Tool == clusterTool {
			fmt.Fprintf(&b, "- step %d: `%s` %s. What the cluster has: %s\n", is.Step, is.Command, is.Problem, is.Valid)
			continue
		}
		fmt.Fprintf(&b, "- %s\n", is)
	}
	return b.String()
}

// issueKnowledge gathers the help page of each offending command plus the concepts
// that match the request and the problem.
func issueKnowledge(issues []Issue, prompt string, indexes []*okfindex.Index) string {
	var b strings.Builder
	seen := map[string]bool{}
	for _, is := range issues {
		q := prompt + " " + is.Command + " " + is.Problem
		for _, h := range okfindex.Search(indexes, q, okfindex.Options{K: 4}) {
			if seen[h.Doc.ID] {
				continue
			}
			seen[h.Doc.ID] = true
			body := okfindex.Excerpt(h.Body(), q, 2500)
			fmt.Fprintf(&b, "<concept id=%q>\n%s\n</concept>\n\n", h.Doc.ID, body)
		}
	}
	return b.String()
}

func askForFix(ctx context.Context, model llm.Provider, system, prompt string, plan *Plan, problems, knowledge string) (*Plan, error) {
	user := fmt.Sprintf(`%s
Request: %s

The previous plan was:
%s

It is wrong:
%s
Using only the commands and flags shown in the knowledge above, write a corrected plan for the request.
If the tool needs a configuration file for this, write it first with a here-document, then pass it to the command.`,
		knowledge, prompt, planCommands(plan), problems)
	if model.Remote() {
		user = Redact(user)
	}
	reply, err := model.Complete(ctx, llm.Request{System: system, User: user, Schema: PlanSchema, MaxTokens: 2048})
	if err != nil {
		return nil, err
	}
	return parsePlan(reply)
}

// repairAfterFailure asks the brain to fix a plan whose command failed when run.
func (r *runner) repairAfterFailure(plan *Plan, results []ran) (*Plan, bool) {
	if r.model == nil {
		return nil, false
	}
	failed := results[len(results)-1]
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	t := ui.Start("Fixing the plan")
	defer t.Done("")
	out := denoise(failed.output)
	if len(out) > 2000 {
		out = out[len(out)-2000:]
	}
	problem := fmt.Sprintf("- `%s` failed with exit code %d:\n%s\n", failed.step.Command, failed.code, out)
	knowledge := issueKnowledge([]Issue{{Command: strings.Split(failed.step.Command, "\n")[0], Problem: lastLines(out, 3)}}, r.prompt, r.indexes)
	fixed, err := askForFix(ctx, r.model, r.system, r.prompt, plan, problem, knowledge)
	if err != nil || len(fixed.Steps) == 0 {
		return nil, false
	}
	fixed = dropLearnedInstalls(fixed, r.lf)
	if issues := append(Validate(fixed, r.lf), r.inv.Check(fixed)...); len(issues) > 0 {
		ui.Detail("the fixed plan still fails the checker: %s", issues[0])
		return nil, false
	}
	if planCommands(fixed) == planCommands(plan) {
		return nil, false // nothing changed: don't run the same thing twice
	}
	r.failedBefore = &failed
	return fixed, true
}

func (r *runner) recordRuntimeLesson(plan *Plan) {
	f := r.failedBefore
	out := lastLines(denoise(f.output), 3)
	args := check.ShellFields(strings.Split(f.step.Command, "\n")[0])
	tool := "kube"
	if len(args) > 0 {
		tool = strings.TrimSuffix(filepath.Base(args[0]), ".exe")
	}
	record(r.lf, tool, lessons.Lesson{
		Title: fmt.Sprintf("%s failed: %s", clip(strings.Split(f.step.Command, "\n")[0], 60), clip(out, 80)),
		Asked: r.prompt,
		Wrong: fmt.Sprintf("`%s` failed (exit %d): %s", strings.Split(f.step.Command, "\n")[0], f.code, out),
		Works: planCommands(plan),
	})
}

func record(lf *lock.File, tool string, l lessons.Lesson) {
	l.Tool = tool
	if t, ok := lf.Tools[tool]; ok {
		l.Version = t.Version
	}
	folder, err := lessons.Record(l)
	if err != nil {
		ui.Detail("lesson not saved: %v", err)
		return
	}
	_ = os.Remove(filepath.Join(paths.Bundles(), folder, okfindex.FileName))
	if _, err := install.IndexBundle(folder); err != nil {
		ui.Detail("lesson index: %v", err)
	}
	ui.Info("%s %s", ui.Brand("✻"), ui.Dim("Learned: "+l.Title))
}

func planCommands(p *Plan) string {
	var cmds []string
	for _, s := range p.Steps {
		cmds = append(cmds, s.Command)
	}
	return strings.Join(cmds, "\n")
}

var (
	readsStdinRe = regexp.MustCompile(`^\s*kubectl\s+(apply|create|replace)\b.*\s(-f|--filename)(\s+|=)-(\s|$)`)
	writesYAMLRe = regexp.MustCompile(`\s(-o|--output)(\s+|=)(yaml|json)\b`)
)

// joinStdin repairs a plan that renders YAML in one step and reads it from stdin in the
// next ("kubectl create deployment ... --dry-run=client -o yaml", then "kubectl apply -f -"):
// each step runs on its own, so the second would read nothing. They become one pipeline.
func joinStdin(p *Plan) bool {
	changed := false
	for i := 0; i+1 < len(p.Steps); i++ {
		a, b := p.Steps[i], p.Steps[i+1]
		yamlToApply := writesYAMLRe.MatchString(a.Command) && !strings.Contains(a.Command, "|") &&
			readsStdinRe.MatchString(b.Command) && !strings.Contains(b.Command, "|")
		// "kubectl get nodes" then "grep -c Ready": a filter on its own has no input
		outputToFilter := bareFilter(b.Command) && !strings.Contains(a.Command, "<<") && !strings.Contains(a.Command, ">")
		if !yamlToApply && !outputToFilter {
			continue
		}
		risk := b.Risk
		if rank[a.Risk] > rank[risk] || outputToFilter {
			risk = a.Risk // a filter adds no risk of its own (Classify still checks the whole line)
		}
		joined := Step{Command: strings.TrimSpace(a.Command) + " | " + strings.TrimSpace(b.Command), Why: b.Why, Risk: risk}
		p.Steps = append(append(p.Steps[:i:i], joined), p.Steps[i+2:]...)
		changed = true
	}
	return changed
}

var filterNameRe = regexp.MustCompile(`^(grep|egrep|wc|head|tail|sort|uniq|cut|jq|column|tr|nl)$`)

// bareFilter reports whether a step is only a text filter with nothing to read:
// no file argument, no pipe. grep and jq take one non-flag argument (the pattern);
// the others take none but numbers.
func bareFilter(cmd string) bool {
	if strings.ContainsAny(cmd, "|;&<>\n") {
		return false
	}
	f := strings.Fields(cmd)
	if len(f) == 0 || !filterNameRe.MatchString(f[0]) {
		return false
	}
	var args []string
	for _, a := range f[1:] {
		if !strings.HasPrefix(a, "-") {
			args = append(args, a)
		}
	}
	switch f[0] {
	case "grep", "egrep", "jq":
		return len(args) <= 1 && !(len(args) == 1 && fileExists(strings.Trim(args[0], `'"`)))
	case "tr", "cut":
		return true // tr's sets and cut's lists are not files
	}
	for _, a := range args {
		if strings.Trim(a, "0123456789") != "" {
			return false
		}
	}
	return true
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

var (
	commandLineRe = regexp.MustCompile(`^\s*(kube|kubectl|helm|kubeadm)\s+[a-z][\w-]*`)
	// "kube get pods": the brain meant kubectl (kube's own subcommands are kept)
	kubeAsKubectlRe = regexp.MustCompile(`^\s*kube\s+(get|describe|create|apply|delete|scale|rollout|logs|exec|expose|set|label|annotate|patch|edit|top|port-forward|config|cluster-info|explain|run|cordon|uncordon|drain|taint|wait|diff|replace|autoscale|api-resources|version)\b`)
	neverEndsRe     = regexp.MustCompile(`\b(port-forward|attach|proxy)\b|\s(-w|--watch|--watch-only)(\s|=|$)|\blogs\b.*\s(-f|--follow)(\s|=|$)`)
	// commands that only exist to run until stopped; anything else just loses its watch/follow flag
	foreverRe   = regexp.MustCompile(`\b(port-forward|attach|proxy)\b`)
	watchFlagRe = regexp.MustCompile(`\s(-w|--watch|--watch-only)(=(true|false))?(\s|$)`)
	followRe    = regexp.MustCompile(`\s(-f|--follow)(=(true|false))?(\s|$)`)
	logsRe      = regexp.MustCompile(`\blogs\b`)
	// "> file" at the end of a command, and -o yaml/json: output saved to a scratch file
	redirectRe    = regexp.MustCompile(`\s*>\s*([\w./-]+)\s*$`)
	outputRe      = regexp.MustCompile(`\s(-o|--output)(=|\s+)(yaml|json)\b`)
	verbosityRe   = regexp.MustCompile(`\s(-v|--v)(=|\s+)\d+\b`)
	asksVerboseRe = regexp.MustCompile(`(?i)\b(verbose|verbosity|debug)\b`)
	asksToWatchRe = regexp.MustCompile(`(?i)\b(port[- ]?forward|forward|watch|follow|stream|tail|attach|proxy)\b`)
)

// tidyPlan repairs what small models often get wrong in a plan's shape, before any check:
//   - commands written into "question" become the steps (or are dropped when there are steps);
//   - "kube get pods" becomes "kubectl get pods" (kube install/... are kube's own);
//   - kubectl's -v=N debug logging is dropped unless asked for;
//   - commands that never finish (port-forward, --watch, logs -f) are dropped unless asked for.
func tidyPlan(p *Plan, prompt string) {
	if q := strings.TrimSpace(p.Question); q != "" && commandLineRe.MatchString(q) {
		if len(p.Steps) == 0 {
			for _, line := range strings.Split(q, "\n") {
				if line = strings.TrimSpace(line); commandLineRe.MatchString(line) {
					p.Steps = append(p.Steps, Step{Command: line, Risk: RiskRead}) // Classify raises it to what kube detects
				}
			}
		}
		p.Question = ""
	}
	var keep []Step
	for _, s := range p.Steps {
		if kubeAsKubectlRe.MatchString(s.Command) {
			s.Command = strings.Replace(s.Command, "kube", "kubectl", 1)
		}
		if strings.HasPrefix(strings.TrimSpace(s.Command), "kubectl") && !asksVerboseRe.MatchString(prompt) {
			s.Command = verbosityRe.ReplaceAllString(s.Command, "") // debug logging nobody asked for
		}
		if neverEndsRe.MatchString(s.Command) && !asksToWatchRe.MatchString(prompt) {
			if foreverRe.MatchString(s.Command) {
				ui.Detail("dropped %q: it never finishes, and the request did not ask for it", s.Command)
				continue
			}
			// "kubectl scale ... --watch": the step is wanted, the watching is not
			c := watchFlagRe.ReplaceAllString(s.Command, " ")
			if logsRe.MatchString(c) {
				c = followRe.ReplaceAllString(c, " ")
			}
			ui.Detail("removed watching from %q: the request did not ask to watch", s.Command)
			s.Command = strings.Join(strings.Fields(c), " ")
		}
		keep = append(keep, s)
	}
	p.Steps = dropScratchFiles(keep, prompt)
}

var scratchUseRe = regexp.MustCompile(`^\s*(cat|rm(\s+-f)?)\s+(\S+)\s*$`)

// dropScratchFiles undoes a pattern small models like: save a command's output to a
// file nobody asked for ("... -o yaml > out.yaml"), then cat it and rm it. The command
// runs on its own instead, and its output is shown directly.
func dropScratchFiles(steps []Step, prompt string) []Step {
	for i := 0; i < len(steps); i++ {
		m := redirectRe.FindStringSubmatch(steps[i].Command)
		if m == nil || strings.Contains(prompt, m[1]) || strings.Contains(prompt, filepath.Base(m[1])) {
			continue
		}
		file := m[1]
		uses := map[int]bool{}
		onlyScratch := true
		for j := i + 1; j < len(steps); j++ {
			if !strings.Contains(steps[j].Command, file) {
				continue
			}
			if u := scratchUseRe.FindStringSubmatch(steps[j].Command); u != nil && u[3] == file {
				uses[j] = true
			} else {
				onlyScratch = false
			}
		}
		if !onlyScratch {
			continue
		}
		c := redirectRe.ReplaceAllString(steps[i].Command, "")
		c = outputRe.ReplaceAllString(c, "")
		ui.Detail("ran %q without the scratch file %s", c, file)
		steps[i].Command = strings.TrimSpace(c)
		var keep []Step
		for j, s := range steps {
			if !uses[j] {
				keep = append(keep, s)
			}
		}
		steps = keep
	}
	return steps
}

const fileTool = "files" // Issue.Tool for files a plan reads that are not there

var (
	fileFlagRe   = regexp.MustCompile(`(?:^|\s)(?:-f|--filename)(?:\s+|=)([^\s|;&<>]+)`)
	writesFileRe = regexp.MustCompile(`(?:>|\btee(?:\s+-a)?)\s*['"]?([^\s'"|;&<>]+)`)
)

// missingFiles finds steps that read a local file (-f path) which neither exists nor is
// written by an earlier step: "kubectl apply -f scale-web.yaml" for a file nobody wrote.
func missingFiles(p *Plan) []Issue {
	written := map[string]bool{}
	var issues []Issue
	for i, st := range p.Steps {
		for _, m := range fileFlagRe.FindAllStringSubmatch(st.Command, -1) {
			f := strings.Trim(m[1], `'"`)
			if f == "-" || strings.Contains(f, "://") || strings.ContainsAny(f, "$*`") || written[f] {
				continue
			}
			if _, err := os.Stat(f); err == nil {
				continue
			}
			issues = append(issues, Issue{Step: i + 1, Tool: fileTool, Command: st.Command,
				Problem: fmt.Sprintf("reads %s, which does not exist and no earlier step writes it; use a command that makes the change directly", f)})
		}
		for _, m := range writesFileRe.FindAllStringSubmatch(st.Command, -1) {
			written[m[1]] = true
		}
	}
	return issues
}
