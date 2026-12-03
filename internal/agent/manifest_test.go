package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestIsManifestRequest(t *testing.T) {
	yes := []string{
		"write a deployment yaml for nginx with 3 replicas",
		"generate a manifest for redis",
		"can you create a configmap yaml with LOG_LEVEL=debug",
		"add a readiness probe to web.yaml",
		"please fix deploy/app.yml",
		"give me kubernetes manifests for a postgres statefulset",
	}
	no := []string{
		"what is a configmap?",
		"how do I write a deployment yaml?",
		"restart nginx in demopod",
		"create a deployment nginx",
		"show me the yaml of pod demopod",
		"list pods",
	}
	for _, p := range yes {
		if !IsManifestRequest(p) {
			t.Errorf("%q: want manifest request", p)
		}
	}
	for _, p := range no {
		if IsManifestRequest(p) {
			t.Errorf("%q: not a manifest request", p)
		}
	}
}

func TestSafePath(t *testing.T) {
	for _, p := range []string{"a.yaml", "k8s/b.yml", "./c.yaml"} {
		if err := safePath(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"/etc/x.yaml", "../x.yaml", "a/../../x.yaml", "x.sh", "~/x.yaml", ""} {
		if safePath(p) == nil {
			t.Errorf("%s: want refused", p)
		}
	}
}

const goodDeploy = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
spec:
  replicas: 3
  selector:
    matchLabels:
      app.kubernetes.io/name: web
  template:
    metadata:
      labels:
        app.kubernetes.io/name: web
    spec:
      containers:
        - name: web
          image: nginx:1.27
          resources:
            requests: {cpu: 100m, memory: 64Mi}
            limits: {cpu: 500m, memory: 128Mi}
---
apiVersion: v1
kind: Service
metadata:
  name: web
spec:
  selector:
    app.kubernetes.io/name: web
  ports:
    - port: 80
`

func TestCheckManifests(t *testing.T) {
	if f := CheckManifests([]ManifestFile{{Path: "web.yaml", Content: goodDeploy}}); len(f) != 0 {
		t.Fatalf("good file: %v", f)
	}
	bad := strings.Replace(goodDeploy, "      labels:\n        app.kubernetes.io/name: web", "      labels:\n        app.kubernetes.io/name: other", 1)
	bad = strings.Replace(bad, "          image: nginx:1.27\n", "", 1)
	if f := CheckManifests([]ManifestFile{{Path: "a.yaml", Content: strings.Replace(goodDeploy, "nginx:1.27", "nginx", 1)}}); len(f) != 1 || !strings.Contains(f[0].Problem, "version tag") {
		t.Errorf("untagged image: %v", f)
	}
	if f := CheckManifests([]ManifestFile{{Path: "a.yaml", Content: strings.Replace(goodDeploy, "            limits: {cpu: 500m, memory: 128Mi}\n", "", 1)}}); len(f) != 1 || !strings.Contains(f[0].Problem, "resources") {
		t.Errorf("no limits: %v", f)
	}
	f := CheckManifests([]ManifestFile{{Path: "web.yaml", Content: bad}})
	all := ""
	for _, x := range f {
		all += x.String() + "\n"
	}
	for _, want := range []string{"selects no pods", "no image"} {
		if !strings.Contains(all, want) {
			t.Errorf("want %q in:\n%s", want, all)
		}
	}
	for _, c := range []ManifestFile{
		{Path: "x.yaml", Content: "kind: Pod\n  bad: [\n"},
		{Path: "x.yaml", Content: "# nothing\n"},
		{Path: "/etc/x.yaml", Content: goodDeploy},
		{Path: "x.yaml", Content: "apiVersion: v1\nkind: ConfigMap\nmetadata: {}\n"},
	} {
		if len(CheckManifests([]ManifestFile{c})) == 0 {
			t.Errorf("%q: want a finding", c.Content)
		}
	}
	if len(CheckManifests(nil)) == 0 {
		t.Error("no files: want a finding")
	}
}

func TestExistingFiles(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	os.MkdirAll("k8s", 0o755)
	os.WriteFile(filepath.Join("k8s", "web.yaml"), []byte(goodDeploy), 0o644)
	got := existingFiles("add a readiness probe to k8s/web.yaml and missing.yaml")
	if len(got) != 1 || got[0].Path != "k8s/web.yaml" || got[0].Content != goodDeploy {
		t.Fatalf("got %+v", got)
	}
}

func TestLineDiff(t *testing.T) {
	d := strings.Join(LineDiff("a\nb\nc\nd\ne\nf\ng\n", "a\nb\nc\nX\ne\nf\ng\n", 1), "\n")
	if !strings.Contains(d, "- d") || !strings.Contains(d, "+ X") || strings.Contains(d, "  a") {
		t.Fatalf("diff:\n%s", d)
	}
}

func TestCheckRequest(t *testing.T) {
	deployOnly := []ManifestFile{{Path: "web.yaml", Content: strings.SplitN(goodDeploy, "---", 2)[0]}}
	both := []ManifestFile{{Path: "web.yaml", Content: goodDeploy}}
	cases := []struct {
		prompt string
		files  []ManifestFile
		miss   string
	}{
		{"write a deployment yaml for nginx with 3 replicas and a service on port 80", deployOnly, "Service"},
		{"write a deployment yaml for nginx with 3 replicas and a service on port 80", both, ""},
		{"write a deployment yaml for nginx in the shop namespace", deployOnly, ""},
		{"write a deployment yaml with a service account", deployOnly, "ServiceAccount"},
		{"create a namespace yaml called shop", deployOnly, "Namespace"},
		{"write a configmap and deployment yaml", both, "ConfigMap"},
	}
	for _, c := range cases {
		got := ""
		for _, f := range CheckRequest(c.prompt, c.files) {
			got += f.Problem + ";"
		}
		if c.miss == "" && got != "" || c.miss != "" && !strings.Contains(got, "a "+c.miss+",") {
			t.Errorf("%q: want miss %q, got %q", c.prompt, c.miss, got)
		}
	}
}

func TestServiceSelector(t *testing.T) {
	off := strings.Replace(goodDeploy, "  selector:\n    app.kubernetes.io/name: web\n  ports", "  selector:\n    app: web\n  ports", 1)
	f := CheckManifests([]ManifestFile{{Path: "web.yaml", Content: off}})
	if len(f) != 1 || !strings.Contains(f[0].Problem, "traffic nowhere") {
		t.Fatalf("got %v", f)
	}
}

func TestServerCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a fake kubectl")
	}
	t.Setenv("KUBE_AI_HOME", t.TempDir())
	bin := t.TempDir()
	// a fake API server: complains about what each file contains, the way kubectl prints it
	script := `#!/bin/sh
f=$4
if grep -q 'replicas: three' "$f"; then
  echo "Error from server (BadRequest): error when creating \"$f\": Deployment in version \"v1\" cannot be handled as a Deployment: json: cannot unmarshal string into Go struct field DeploymentSpec.spec.replicas of type int32" >&2; exit 1
fi
if grep -q 'namespace: shop' "$f"; then
  echo 'namespace/shop created (server dry run)'
  echo "Error from server (NotFound): error when creating \"$f\": namespaces \"shop\" not found" >&2; exit 1
fi
if grep -q 'kind: Certificate' "$f"; then
  echo "error: resource mapping not found for name: \"web\" namespace: \"\" from \"$f\": no matches for kind \"Certificate\" in version \"cert-manager.io/v1\"" >&2; exit 1
fi
echo "deployment.apps/web created (server dry run)"
`
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	nsAndDeploy := "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: shop\n---\n" + strings.Replace(goodDeploy, "  name: web\nspec:\n  replicas", "  name: web\n  namespace: shop\nspec:\n  replicas", 1)
	cases := []struct {
		content string
		want    string // "" = accepted
		fixable bool
	}{
		{goodDeploy, "", false},
		{strings.Replace(goodDeploy, "replicas: 3", "replicas: three", 1), "cannot unmarshal string", true},
		{nsAndDeploy, "", false}, // the file creates the namespace itself
		{"apiVersion: cert-manager.io/v1\nkind: Certificate\nmetadata:\n  name: web\n", "needs its CRD", false},
	}
	for i, c := range cases {
		got, err := ServerCheck([]ManifestFile{{Path: "web.yaml", Content: c.content}})
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("case %d: want accepted, got %v", i, got)
			}
			continue
		}
		if len(got) != 1 || !strings.Contains(got[0].Problem, c.want) || got[0].Fixable != c.fixable || got[0].File != "web.yaml" {
			t.Errorf("case %d: want %q (fixable %v), got %+v", i, c.want, c.fixable, got)
		}
		if strings.Contains(got[0].Problem, os.TempDir()) {
			t.Errorf("case %d: temp path leaked into %q", i, got[0].Problem)
		}
	}
}
