// Package localmodel manages kube's built-in model: llama.cpp's llama-server
// (downloaded for this OS/arch) and small GGUF models from Hugging Face, all
// checksum-pinned, started by kube on 127.0.0.1 when a prompt needs them.
package localmodel

import "fmt"

// RuntimeTag is the pinned llama.cpp release.
const RuntimeTag = "b12835"

type asset struct {
	File   string
	SHA256 string
}

// runtimes are llama.cpp's CPU builds (Metal on Apple Silicon) for each platform.
var runtimes = map[string]asset{
	"linux/amd64":   {"llama-b12835-bin-ubuntu-x64.tar.gz", "8837fe8133ed9da785b83d694ebec67cee71bb7ccbfb507440c70d5694b6eff1"},
	"linux/arm64":   {"llama-b12835-bin-ubuntu-arm64.tar.gz", "af55db953492beea4e21b5b3f394ab07ee435091f4e8b562ee84fb85fccba179"},
	"darwin/arm64":  {"llama-b12835-bin-macos-arm64.tar.gz", "57ea866a49c7e549d250955764b084cc93d19d46fef13ecd53aa389310a129c7"},
	"darwin/amd64":  {"llama-b12835-bin-macos-x64.tar.gz", "08ae2dafd993c7ca6920f3c9863bbcfd96525b3b61905af533354eaedb4d40dd"},
	"windows/amd64": {"llama-b12835-bin-win-cpu-x64.zip", "be1493ce6ea53672105edf5a821ea2dc7c812a8e596e1aa31347313699afb3e7"},
	"windows/arm64": {"llama-b12835-bin-win-cpu-arm64.zip", "9a842c358749645a18935773843f2f3a81efa4a25b0768b71bda998410190460"},
}

func runtimeURL(a asset) string {
	return fmt.Sprintf("https://github.com/ggml-org/llama.cpp/releases/download/%s/%s", RuntimeTag, a.File)
}

// Model is one downloadable GGUF.
type Model struct {
	Tier    string // small | medium | large | embed
	Repo    string // Hugging Face repository
	File    string
	SHA256  string
	Size    int64
	Context int    // context window kube asks llama-server for
	Note    string // shown by `kube model list`
}

func (m Model) URL() string {
	return fmt.Sprintf("https://huggingface.co/%s/resolve/main/%s", m.Repo, m.File)
}

// Models are the tiers kube offers. The chat tiers are instruction-tuned coder
// models, good at commands and YAML; the embed tier powers semantic search in the OKF index.
var Models = []Model{
	{Tier: "small", Repo: "Qwen/Qwen2.5-Coder-1.5B-Instruct-GGUF", File: "qwen2.5-coder-1.5b-instruct-q4_k_m.gguf",
		SHA256: "cc324af070c2ecbfd324a30884d2f951a7ff756aba85cb811a6ec436933bb046", Size: 1117320768, Context: 8192,
		Note: "fastest; runs on any laptop CPU"},
	{Tier: "medium", Repo: "Qwen/Qwen2.5-Coder-3B-Instruct-GGUF", File: "qwen2.5-coder-3b-instruct-q4_k_m.gguf",
		SHA256: "724fb256bec1ff062b2f65e4569e871ad2e95ab2a3989723d1769c54294730b7", Size: 2104932800, Context: 8192,
		Note: "better plans; needs about 4 GB of free memory"},
	{Tier: "large", Repo: "Qwen/Qwen2.5-Coder-7B-Instruct-GGUF", File: "qwen2.5-coder-7b-instruct-q4_k_m.gguf",
		SHA256: "509287f78cb4d4cf6b3843734733b914b2c158e43e22a7f4bf5e963800894d3c", Size: 4683073536, Context: 16384,
		Note: "7B; stronger on open-ended tasks; needs about 8 GB of free memory and is 4-6x slower than small on a CPU"},
	{Tier: "embed", Repo: "CompendiumLabs/bge-small-en-v1.5-gguf", File: "bge-small-en-v1.5-q8_0.gguf",
		SHA256: "ec38e8da142596baa913124ae50550de284b6916bf59577ef2f0cb9660c2f514", Size: 36806944, Context: 512,
		Note: "semantic search over bundles (37 MB); pulled with any chat tier"},
}

// ChatTiers are the chat tiers, best first.
var ChatTiers = []string{"large", "medium", "small"}

// BestInstalled is the best chat tier that is downloaded, or "".
func BestInstalled() string {
	for _, t := range ChatTiers {
		if m, ok := Find(t); ok && Installed(m) {
			return t
		}
	}
	return ""
}

func Find(tier string) (Model, bool) {
	for _, m := range Models {
		if m.Tier == tier {
			return m, true
		}
	}
	return Model{}, false
}
