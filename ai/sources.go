package ai

import "strings"

// Where the local model comes from. Everything that is downloaded is
// named here, with its size and its SHA-256: a file that does not match
// is deleted, not used.
//
// The addresses are the upstream ones: llama.cpp's releases on GitHub and
// the model files on Hugging Face. Decision D23 is to mirror them on the
// app's own download host once there is one. Then set Mirror; nothing
// else changes, as the files keep their names and their checksums.

// Mirror, when set, is the address of a folder that holds every file
// below under its own name: "https://downloads.example.com/ai". It can
// be set when the app is built: -ldflags "-X brr/ai.Mirror=https://…".
var Mirror = ""

// File is one download.
type File struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"-"`
}

// Address is where the file is fetched from.
func (f File) Address() string {
	if Mirror != "" {
		return strings.TrimRight(Mirror, "/") + "/" + f.Name
	}
	return f.URL
}

// LlamaBuild is the build of llama.cpp the helper comes from: the one
// the models were tested with. Its numbered builds carry the programs;
// its versioned releases do not.
const LlamaBuild = "b13368"

const llamaReleases = "https://github.com/ggml-org/llama.cpp/releases/download/" + LlamaBuild + "/"

// helpers are llama.cpp's own programs (MIT), by system and processor.
// There is none for Intel Macs.
var helpers = map[string]File{
	"darwin/arm64": {
		Name:   "llama-" + LlamaBuild + "-bin-macos-arm64.tar.gz",
		URL:    llamaReleases + "llama-" + LlamaBuild + "-bin-macos-arm64.tar.gz",
		Bytes:  17629551,
		SHA256: "615d610946ca893197d29d6fe4fced29db4a65aafc06c6883617902cdf8b066c",
	},
	"windows/amd64": {
		Name:   "llama-" + LlamaBuild + "-bin-win-cpu-x64.zip",
		URL:    llamaReleases + "llama-" + LlamaBuild + "-bin-win-cpu-x64.zip",
		Bytes:  27446602,
		SHA256: "6ddc1b22f4d41c191097cb1474e6ccc64d76f006c2b178cb04c61e64cddc103f",
	},
	"windows/arm64": {
		Name:   "llama-" + LlamaBuild + "-bin-win-cpu-arm64.zip",
		URL:    llamaReleases + "llama-" + LlamaBuild + "-bin-win-cpu-arm64.zip",
		Bytes:  15285060,
		SHA256: "657c75770f99e64ad1be8714244af0889e68fa77cb12fc080867e497286c7598",
	},
	// The ones for Linux need the system's OpenMP library (libgomp1 on
	// Ubuntu and Debian), which a desktop has.
	"linux/amd64": {
		Name:   "llama-" + LlamaBuild + "-bin-ubuntu-x64.tar.gz",
		URL:    llamaReleases + "llama-" + LlamaBuild + "-bin-ubuntu-x64.tar.gz",
		Bytes:  24501903,
		SHA256: "20bc773e5520fd593df1cd7f51d9845f4b7e565296fbda940db739727358ba83",
	},
	"linux/arm64": {
		Name:   "llama-" + LlamaBuild + "-bin-ubuntu-arm64.tar.gz",
		URL:    llamaReleases + "llama-" + LlamaBuild + "-bin-ubuntu-arm64.tar.gz",
		Bytes:  19904357,
		SHA256: "d8d87879ea308f4f3e6bfcd2ed2b913e39da20d1da890958607be6aa51494580",
	},
}

// Model is a model file that the llama.cpp helper runs.
type Model struct {
	ID   string
	Name string
	Note string // what tells it from the others, in a few words
	File File
	// Template is how the turns of a prompt are written for this model.
	Template string
}

// chatML is the template of the Qwen models, with their thinking off: it
// made the small model worse and the larger one seven times slower.
const chatML = "chatml"

// Models are the model files on offer (D21), the default first. Both are
// Qwen3 (Apache-2.0) as 4-bit files, the ones the accuracy test used.
// They are conversions by Unsloth, pinned to one revision: the
// publisher's own files are 8-bit only, and half as large again.
var Models = []Model{
	{
		ID: "qwen3-1.7b", Name: "Qwen3 1.7B", Note: "The more exact one.", Template: chatML,
		File: File{
			Name:   "Qwen3-1.7B-Q4_K_M.gguf",
			URL:    "https://huggingface.co/unsloth/Qwen3-1.7B-GGUF/resolve/d7f544eead698dbd1f15126ef60b45a1e1933222/Qwen3-1.7B-Q4_K_M.gguf",
			Bytes:  1107409472,
			SHA256: "b139949c5bd74937ad8ed8c8cf3d9ffb1e99c866c823204dc42c0d91fa181897",
		},
	},
	{
		ID: "qwen3-0.6b", Name: "Qwen3 0.6B", Note: "Smaller and faster, less exact.", Template: chatML,
		File: File{
			Name:   "Qwen3-0.6B-Q4_K_M.gguf",
			URL:    "https://huggingface.co/unsloth/Qwen3-0.6B-GGUF/resolve/50968a4468ef4233ed78cd7c3de230dd1d61a56b/Qwen3-0.6B-Q4_K_M.gguf",
			Bytes:  396705472,
			SHA256: "ac2d97712095a558e31573f62f466a3f9d93990898b0ec79d7c974c1780d524a",
		},
	},
}
