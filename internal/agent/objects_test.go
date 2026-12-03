package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

// A minikube cluster with a bare pod "demopod" running nginx, a Deployment "web",
// and the usual namespaces: the setup from a real session where kube kept
// restarting Deployments and namespaces that do not exist.
const demoCluster = `{"items":[
 {"kind":"Pod","metadata":{"name":"demopod","namespace":"default"},
  "spec":{"containers":[{"name":"nginx","image":"nginx:1.27"}]},"status":{"phase":"Running"}},
 {"kind":"Pod","metadata":{"name":"web-7d4b9c8f6d-x2k9p","namespace":"default",
  "ownerReferences":[{"kind":"ReplicaSet","name":"web-7d4b9c8f6d"}]},
  "spec":{"containers":[{"name":"app","image":"httpd:2.4"}]},"status":{"phase":"Running"}},
 {"kind":"Pod","metadata":{"name":"coredns-1","namespace":"kube-system"},
  "spec":{"containers":[{"name":"coredns","image":"coredns:1.11"}]},"status":{"phase":"Running"}},
 {"kind":"Deployment","metadata":{"name":"web","namespace":"default"},"spec":{"replicas":2}},
 {"kind":"Namespace","metadata":{"name":"default"}},
 {"kind":"Namespace","metadata":{"name":"kube-system"}}
]}`

func demoInventory(t *testing.T) *Inventory {
	t.Helper()
	inv, err := parseInventory([]byte(demoCluster))
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

func TestFactsNameTheBarePod(t *testing.T) {
	inv := demoInventory(t)
	facts := strings.Join(inv.Facts("restart nginx in demopod"), "\n")
	for _, want := range []string{
		`"demopod" is a Pod in namespace default`,
		"nginx (image nginx:1.27)",
		"cannot restart it",
		"kubectl exec demopod -n default -- <command>",
		"The namespaces on the cluster are: default, kube-system.",
	} {
		if !strings.Contains(facts, want) {
			t.Errorf("facts lack %q:\n%s", want, facts)
		}
	}
	if strings.Count(facts, `"demopod" is a Pod`) != 1 {
		t.Errorf("demopod described more than once:\n%s", facts)
	}
	web := strings.Join(inv.Facts("restart web"), "\n")
	if !strings.Contains(web, "kubectl rollout restart deployment/web -n default") {
		t.Errorf("deployment fact missing:\n%s", web)
	}
	pod := strings.Join(inv.Facts("logs of web-7d4b9c8f6d-x2k9p"), "\n")
	if !strings.Contains(pod, "managed by Deployment web") {
		t.Errorf("owner not resolved to the Deployment:\n%s", pod)
	}
	if f := inv.Facts("show me all pods"); len(f) != 0 {
		t.Errorf("no object named, yet facts: %v", f)
	}
	var none *Inventory
	if none.Facts("restart demopod") != nil || none.Check(&Plan{Steps: []Step{{Command: "kubectl get pods -n x"}}}) != nil {
		t.Error("a nil inventory (cluster unreachable) must add nothing")
	}
}

func TestCheckCatchesObjectsTheClusterDoesNotHave(t *testing.T) {
	inv := demoInventory(t)
	bad := []string{
		"kubectl rollout restart deployment/nginx -n demopod", // the namespace and the deployment
		"kubectl rollout restart deployment/nginx",
		"kubectl rollout restart deployment web -n demopod",
		"kubectl exec nginx -- nginx -s reload",
		"kubectl cp ./nginx.conf demo:/etc/nginx/nginx.conf",
		"kubectl scale deploy/api --replicas=3",
	}
	for _, c := range bad {
		if is := inv.Check(&Plan{Steps: []Step{{Command: c}}}); len(is) == 0 {
			t.Errorf("not caught: %s", c)
		}
	}
	is := inv.Check(&Plan{Steps: []Step{{Command: "kubectl rollout restart deployment/nginx -n demopod"}}})
	if len(is) == 0 || !strings.Contains(is[0].Problem, `"demopod" is a Pod in namespace default`) {
		t.Errorf("the finding should say what demopod really is: %v", is)
	}
	good := []string{
		"kubectl exec demopod -- nginx -t",
		"kubectl exec demopod -n default -c nginx -- nginx -s reload",
		"kubectl exec -it demopod -- sh -c 'nginx -t && nginx -s reload'",
		"kubectl cp ./nginx.conf demopod:/etc/nginx/nginx.conf",
		"kubectl cp ./nginx.conf default/demopod:/etc/nginx/nginx.conf",
		"kubectl rollout restart deployment/web",
		"kubectl logs pod/demopod --tail=50",
		"kubectl get pods -A",
		"kubectl get pods -n kube-system",
		"kubectl create namespace demo && kubectl get pods -n demo",
	}
	for _, c := range good {
		if is := inv.Check(&Plan{Steps: []Step{{Command: c}}}); len(is) != 0 {
			t.Errorf("false alarm on %s: %v", c, is)
		}
	}
	// a name an earlier step creates is not checked
	created := &Plan{Steps: []Step{
		{Command: "kubectl create deployment api --image=nginx"},
		{Command: "kubectl scale deployment/api --replicas=3"},
	}}
	if is := inv.Check(created); len(is) != 0 {
		t.Errorf("flagged a deployment the plan creates: %v", is)
	}
	// ...but a name an earlier step only uses still is: copying nginx.conf creates no deployment "nginx"
	copied := &Plan{Steps: []Step{
		{Command: "kubectl cp ./nginx.conf demopod:/etc/nginx/nginx.conf"},
		{Command: "kubectl rollout restart deployment/nginx"},
	}}
	if is := inv.Check(copied); len(is) != 1 || is[0].Step != 2 {
		t.Errorf("want step 2 flagged, got %v", is)
	}
}

// The session's own failure: "restart nginx in demopod" was planned as a rollout
// restart in a namespace called demopod. The checker must send it back with the
// facts, accept the exec plan, and not record a lesson about this cluster's names.
func TestRepairTurnsRolloutIntoExec(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KUBE_AI_HOME", home)
	inv := demoInventory(t)
	lf := &lock.File{Tools: map[string]lock.Tool{}}
	bad := &Plan{Explanation: "x", Steps: []Step{{Command: "kubectl rollout restart deployment/nginx -n demopod", Risk: "change"}}}
	good := Plan{Explanation: "Checks the nginx config in demopod and reloads nginx.", Steps: []Step{
		{Command: "kubectl exec demopod -n default -- nginx -t", Risk: "read"},
		{Command: "kubectl exec demopod -n default -- nginx -s reload", Risk: "change"},
	}}
	brain := &scripted{replies: []Plan{good}}
	think := ui.Start("Thinking")
	fixed, unresolved := checkAndRepair(context.Background(), brain, bad, "restart nginx in demopod", "system", lf, inv, nil, think)
	think.Done("")
	if len(unresolved) != 0 || planCommands(fixed) != planCommands(&good) {
		t.Fatalf("repair not accepted: unresolved=%v plan=%s", unresolved, planCommands(fixed))
	}
	for _, want := range []string{`namespace "demopod"`, `"demopod" is a Pod in namespace default`, "kubectl exec demopod"} {
		if !strings.Contains(brain.asked[0], want) {
			t.Errorf("the brain was not told %q:\n%s", want, brain.asked[0])
		}
	}
	if _, err := os.Stat(filepath.Join(home, "bundles", "_lessons")); err == nil {
		t.Error("a lesson was recorded about this cluster's object names")
	}
}

func TestLoadInventoryAsksKubectl(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a fake kubectl")
	}
	t.Setenv("KUBE_AI_HOME", t.TempDir())
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	script := "#!/bin/sh\necho \"$@\" > " + argsFile + "\ncat <<'JSON'\n" + demoCluster + "\nJSON\n"
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	inv := loadInventory()
	if inv == nil || len(inv.find("Pod", "demopod", "default")) != 1 {
		t.Fatalf("inventory not read: %+v", inv)
	}
	args, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(args), "get pods,deployments,statefulsets,daemonsets,namespaces -A -o json") {
		t.Errorf("unexpected kubectl call: %s", args)
	}
}

// From a real session: the brain planned `kubectl rollout restart demopod -n default`
// for "please restart the nginx server in the demopod". kube must fix that itself.
func TestFixRolloutOfABarePod(t *testing.T) {
	inv := demoInventory(t)
	bad := &Plan{Explanation: "x", Steps: []Step{{Command: "kubectl rollout restart demopod -n default", Risk: "change"}}}
	if is := inv.Check(bad); len(is) == 0 || !strings.Contains(is[0].Problem, "never a pod") {
		t.Fatalf("not caught: %v", is)
	}
	cases := []struct{ prompt, cmd, want string }{
		{"please restart the nginx server in the demopod", "kubectl rollout restart demopod -n default",
			"kubectl exec demopod -n default -- nginx -t\nkubectl exec demopod -n default -- nginx -s reload"},
		{"restart nginx in demopod", "kubectl rollout restart pod/demopod",
			"kubectl exec demopod -n default -- nginx -t\nkubectl exec demopod -n default -- nginx -s reload"},
		{"restart the pod demopod", "kubectl rollout restart pod demopod",
			"kubectl get pod demopod -n default -o yaml | kubectl replace --force -f -"},
		{"restart web", "kubectl rollout restart web", "kubectl rollout restart deployment/web -n default"},
		{"restart web-7d4b9c8f6d-x2k9p", "kubectl rollout restart web-7d4b9c8f6d-x2k9p",
			"kubectl rollout restart deployment/web -n default"},
	}
	for _, c := range cases {
		got := inv.Fix(&Plan{Steps: []Step{{Command: c.cmd, Risk: "change"}}}, c.prompt)
		if got == nil {
			t.Errorf("%q: not fixed", c.cmd)
			continue
		}
		if planCommands(got) != c.want {
			t.Errorf("%q for %q:\n got %s\nwant %s", c.cmd, c.prompt, planCommands(got), c.want)
		}
		if is := inv.Check(got); len(is) != 0 {
			t.Errorf("the fixed plan fails the check: %v", is)
		}
	}
	recreate := inv.Fix(&Plan{Steps: []Step{{Command: "kubectl rollout restart pod demopod"}}}, "restart the pod demopod")
	if Classify(recreate.Steps[0].Command, recreate.Steps[0].Risk) != RiskDestructive || !strings.Contains(recreate.Explanation, "lost") {
		t.Errorf("recreating a bare pod must be destructive and say what is lost: %+v", recreate)
	}
	for _, ok := range []string{"kubectl rollout restart deployment/web", "kubectl exec demopod -- nginx -s reload", "kubectl get pods"} {
		if inv.Fix(&Plan{Steps: []Step{{Command: ok}}}, "x") != nil {
			t.Errorf("changed a correct plan: %s", ok)
		}
	}
}

func TestWholeSentences(t *testing.T) {
	for in, want := range map[string]string{
		"It failed. If the nginx pod is a `":    "It failed.",
		"It runs nginx 1.27 and":                "It runs nginx 1.27 and",
		"Done.":                                 "Done.",
		"kubectl rollout status deployment/web": "kubectl rollout status deployment/web",
	} {
		if got := wholeSentences(in); got != want {
			t.Errorf("wholeSentences(%q) = %q, want %q", in, got, want)
		}
	}
}

// The user's own cluster: demopod's container is named "demopod" and runs the image "nginx".
const userCluster = `{"items":[
 {"kind":"Pod","metadata":{"name":"demopod","namespace":"default"},
  "spec":{"containers":[{"name":"demopod","image":"nginx"}]},"status":{"phase":"Running"}},
 {"kind":"Namespace","metadata":{"name":"default"}},
 {"kind":"Namespace","metadata":{"name":"demo"}},
 {"kind":"Namespace","metadata":{"name":"kube-system"}}
]}`

func TestRestartIsPlannedFromTheClusterNotTheBrain(t *testing.T) {
	inv, err := parseInventory([]byte(userCluster))
	if err != nil {
		t.Fatal(err)
	}
	reload := "kubectl exec demopod -n default -- nginx -t\nkubectl exec demopod -n default -- nginx -s reload"
	recreate := "kubectl get pod demopod -n default -o yaml | kubectl replace --force -f -"
	for prompt, want := range map[string]string{
		"please restart the nginx server in the demopod":                                     reload,
		"restart nginx in demopod":                                                           reload,
		"restart nginx in the pod demopod":                                                   reload,
		"nginx server is running in the container demopod, please restart that nginx server": reload,
		"reload demopod":          reload,
		"restart the pod demopod": recreate,
	} {
		p := inv.RestartPlan(prompt)
		if p == nil {
			t.Errorf("%q: no plan", prompt)
			continue
		}
		if got := planCommands(p); got != want {
			t.Errorf("%q:\n got %s\nwant %s", prompt, got, want)
		}
	}
	for _, prompt := range []string{
		"how to restart nginx server?", "show me the restart count of demopod", "is demopod restarting?", "restart nginx", // nginx names no container here
		"copy the file ./nginx.conf to the demopod container at /etc/nginx folder",
	} {
		if p := inv.RestartPlan(prompt); p != nil {
			t.Errorf("%q should go to the brain, got %s", prompt, planCommands(p))
		}
	}
	// the brain's third wrong plan, from the same session
	sel := &Plan{Steps: []Step{{Command: "kubectl rollout restart --selector=app=nginx -n default", Risk: "change"}}}
	if got := inv.Fix(sel, "please restart the nginx server in the demopod"); got == nil || planCommands(got) != reload {
		t.Errorf("selector plan not fixed: %+v", got)
	}
}
