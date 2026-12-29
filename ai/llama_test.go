package ai

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// served is a Fetcher over files held in memory: no network.
type served map[string][]byte

func (s served) fetch(ctx context.Context, url string) (io.ReadCloser, int64, error) {
	data, ok := s[url]
	if !ok {
		return nil, 0, errors.New("404 Not Found")
	}
	return io.NopCloser(bytes.NewReader(data)), int64(len(data)), nil
}

// fileOf describes data as a download.
func fileOf(name string, data []byte) File {
	sum := sha256.Sum256(data)
	return File{Name: name, URL: "https://example.invalid/" + name, Bytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
}

type entry struct {
	name, body, link string
	mode             int64
}

func tarball(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	w := tar.NewWriter(zipped)
	for _, e := range entries {
		header := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		switch {
		case e.link != "":
			header.Typeflag, header.Linkname, header.Size = tar.TypeSymlink, e.link, 0
		case strings.HasSuffix(e.name, "/"):
			header.Typeflag, header.Mode = tar.TypeDir, 0o755
		}
		if err := w.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			_, _ = w.Write([]byte(e.body))
		}
	}
	_ = w.Close()
	_ = zipped.Close()
	return out.Bytes()
}

func zipped(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, e := range entries {
		f, err := w.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(e.body))
	}
	_ = w.Close()
	return out.Bytes()
}

func listing(t *testing.T, dir string) string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if rel, _ := filepath.Rel(dir, path); rel != "." {
			names = append(names, filepath.ToSlash(rel))
		}
		return nil
	})
	return strings.Join(names, " ")
}

func TestDownloadIsChecked(t *testing.T) {
	dir := t.TempDir()
	data := []byte("the model")
	good := fileOf("model.gguf", data)
	path := filepath.Join(dir, "models", good.Name)
	var seen int64
	if err := download(context.Background(), served{good.URL: data}.fetch, good, path, func(n int64) { seen += n }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(data) || seen != good.Bytes || listing(t, dir) != "models models/model.gguf" {
		t.Errorf("the file holds %q, progress said %d, the folder holds %s", got, seen, listing(t, dir))
	}

	for name, c := range map[string]struct {
		served []byte
		says   string
	}{
		"another file":  {[]byte("the m0del"), "is not the file that was expected"},
		"a longer file": {[]byte("the model, and more"), "is not the file that was expected"},
		"a short file":  {[]byte("the"), "is not the file that was expected"},
	} {
		path := filepath.Join(t.TempDir(), good.Name)
		err := download(context.Background(), served{good.URL: c.served}.fetch, good, path, nil)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		if left := listing(t, filepath.Dir(path)); left != "" {
			t.Errorf("%s leaves %s", name, left)
		}
	}

	if err := download(context.Background(), served{}.fetch, good, filepath.Join(dir, "x"), nil); err == nil || !strings.Contains(err.Error(), "model.gguf could not be downloaded: 404") {
		t.Errorf("a file that is not there: %v", err)
	}
	if err := download(context.Background(), nil, good, filepath.Join(dir, "x"), nil); err == nil || !strings.Contains(err.Error(), "does not download") {
		t.Errorf("with nothing to download with: %v", err)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if err := download(stopped, served{good.URL: data}.fetch, good, filepath.Join(dir, "y"), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("a download that was stopped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "y.part")); err == nil {
		t.Error("a download that was stopped leaves its part")
	}
}

// A mirror serves the same files under their names: one setting moves every download.
func TestMirror(t *testing.T) {
	f := Models[0].File
	if f.Address() != f.URL || !strings.HasPrefix(f.URL, "https://huggingface.co/") {
		t.Errorf("without a mirror: %s", f.Address())
	}
	Mirror = "https://downloads.example.com/ai/"
	defer func() { Mirror = "" }()
	if got := f.Address(); got != "https://downloads.example.com/ai/Qwen3-1.7B-Q4_K_M.gguf" {
		t.Errorf("with a mirror: %s", got)
	}
	if got := helpers["windows/amd64"].Address(); got != "https://downloads.example.com/ai/llama-"+LlamaBuild+"-bin-win-cpu-x64.zip" {
		t.Errorf("with a mirror: %s", got)
	}
}

// Every download is pinned: an address over HTTPS, a size and a checksum.
func TestSourcesArePinned(t *testing.T) {
	files := []File{}
	for _, f := range helpers {
		files = append(files, f)
	}
	for _, m := range Models {
		files = append(files, m.File)
	}
	for _, f := range files {
		if !strings.HasPrefix(f.URL, "https://") || !strings.HasSuffix(f.URL, "/"+f.Name) || f.Bytes <= 0 || len(f.SHA256) != 64 {
			t.Errorf("%+v", f)
		}
	}
	for _, platform := range []string{"darwin/arm64", "windows/amd64", "windows/arm64", "linux/amd64", "linux/arm64"} {
		if _, ok := helpers[platform]; !ok {
			t.Errorf("no helper for %s", platform)
		}
	}
}

func TestUnpack(t *testing.T) {
	skipLinks := runtime.GOOS == "windows"
	entries := []entry{{name: "llama/"}, {name: "llama/tool", body: "run", mode: 0o755}, {name: "llama/lib.1.dylib", body: "code", mode: 0o644}}
	if !skipLinks {
		entries = append(entries, entry{name: "llama/lib.dylib", link: "lib.1.dylib"})
	}
	dir := t.TempDir()
	archive := filepath.Join(dir, "a.tar.gz")
	_ = os.WriteFile(archive, tarball(t, entries...), 0o644)
	into := filepath.Join(dir, "out")
	if err := unpack(archive, into); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(into, "llama", "tool")); err != nil || (!skipLinks && info.Mode()&0o111 == 0) {
		t.Errorf("the program: %v %v", info, err)
	}
	if !skipLinks {
		if got, err := os.ReadFile(filepath.Join(into, "llama", "lib.dylib")); err != nil || string(got) != "code" {
			t.Errorf("the link: %q %v", got, err)
		}
	}

	archive = filepath.Join(dir, "a.zip")
	_ = os.WriteFile(archive, zipped(t, entry{name: "tool.exe", body: "run"}, entry{name: "sub/lib.dll", body: "code"}), 0o644)
	into = filepath.Join(dir, "zip")
	if err := unpack(archive, into); err != nil {
		t.Fatal(err)
	}
	if got := listing(t, into); got != "sub sub/lib.dll tool.exe" {
		t.Errorf("the zip unpacks to %s", got)
	}

	// Nothing is written outside the folder.
	for name, data := range map[string][]byte{
		"up.tar.gz":      tarball(t, entry{name: "../escaped", body: "x"}),
		"root.tar.gz":    tarball(t, entry{name: "/tmp/escaped", body: "x"}),
		"link.tar.gz":    tarball(t, entry{name: "a/link", link: "../../escaped"}),
		"abslink.tar.gz": tarball(t, entry{name: "link", link: "/etc/hosts"}),
		"up.zip":         zipped(t, entry{name: "../escaped", body: "x"}),
	} {
		if skipLinks && strings.Contains(name, "link") {
			continue
		}
		archive := filepath.Join(dir, name)
		_ = os.WriteFile(archive, data, 0o644)
		into := filepath.Join(dir, "bad", name)
		if err := unpack(archive, into); err == nil {
			t.Errorf("%s was unpacked: %s", name, listing(t, filepath.Dir(into)))
		}
		if _, err := os.Stat(filepath.Join(dir, "bad", "escaped")); err == nil {
			t.Errorf("%s wrote outside its folder", name)
		}
	}
}

// The local model, from "needs a download" to an answer, with a stand-in
// for the helper: a script that answers as llama-completion does.
func TestLlama(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for the helper is a shell script")
	}
	dir := filepath.Join(t.TempDir(), "ai")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$(dirname \"$0\")/args.txt\"\n" +
		"while [ $# -gt 0 ]; do [ \"$1\" = -f ] && cp \"$2\" \"$(dirname \"$0\")/prompt.txt\"; [ \"$1\" = -jf ] && cp \"$2\" \"$(dirname \"$0\")/schema.json\"; shift; done\n" +
		"echo '{\"actions\":[{\"type\":\"case\",\"to\":\"upper\"}]} [end of text]'\n"
	archive := tarball(t, entry{name: "llama-x/"}, entry{name: "llama-x/" + helperName, body: script, mode: 0o755})
	weights := []byte("weights")
	helpers["test/any"] = fileOf("llama-x.tar.gz", archive)
	defer delete(helpers, "test/any")
	model := Model{ID: "tiny", Name: "Tiny", Template: chatML, File: fileOf("tiny.gguf", weights)}
	files := served{helpers["test/any"].URL: archive, model.File.URL: weights}
	l := &llama{dir: dir, model: model, fetch: files.fetch, platform: "test/any"}

	status := l.Status()
	if status.State != NeedsDownload || len(status.Download.Files) != 2 || status.Download.Bytes != int64(len(archive)+len(weights)) {
		t.Fatalf("before the download: %+v", status)
	}
	if _, err := l.Complete(context.Background(), Prompt{}); err == nil {
		t.Error("it answered before the download")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("asking for the status made the folder")
	}
	var done, total int64
	if err := l.Install(context.Background(), func(d, of int64) { done, total = d, of }); err != nil {
		t.Fatal(err)
	}
	if done != total || total != status.Download.Bytes {
		t.Errorf("progress ended at %d of %d", done, total)
	}
	if got := listing(t, dir); got != "llama-"+LlamaBuild+" llama-"+LlamaBuild+"/llama-x llama-"+LlamaBuild+"/llama-x/"+helperName+" models models/tiny.gguf" {
		t.Errorf("after the download the folder holds %s", got)
	}
	if status := l.Status(); status.State != Ready {
		t.Fatalf("after the download: %+v", status)
	}

	got, err := Suggest(context.Background(), l, Request{Text: "capitals", Names: []string{"a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if names := renamed(t, got.Chain, "a.txt"); names[0] != "A.txt" {
		t.Errorf("the chain gives %v", names)
	}
	helperDir := filepath.Dir(l.helper())
	args, _ := os.ReadFile(filepath.Join(helperDir, "args.txt"))
	for _, want := range []string{"-m\n" + l.modelPath() + "\n", "-jf\n", "--temp\n0\n", "-c\n4096\n-b\n4096\n", "--offline\n", "-no-cnv\n"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("the helper was not given %q: %s", want, args)
		}
	}
	prompt, _ := os.ReadFile(filepath.Join(helperDir, "prompt.txt"))
	if !strings.HasPrefix(string(prompt), "<|im_start|>system\nYou turn a file-renaming request") ||
		!strings.HasSuffix(string(prompt), "<|im_start|>user\nRequest: capitals\nExample file names:\n- a.txt<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n") {
		t.Errorf("the prompt: %s", prompt)
	}
	if schema, _ := os.ReadFile(filepath.Join(helperDir, "schema.json")); string(schema) != string(ask(Request{Text: "capitals"}).Schema) {
		t.Errorf("the schema: %s", schema)
	}

	// A model file of another size is not the model: it is downloaded again.
	_ = os.WriteFile(l.modelPath(), []byte("half"), 0o644)
	if status := l.Status(); status.State != NeedsDownload || len(status.Download.Files) != 1 || status.Download.Files[0].Name != "tiny.gguf" {
		t.Errorf("with half a model: %+v", status)
	}

	// A helper that fails is tried once more without the graphics
	// processor, and then its last words are passed on.
	failing := tarball(t, entry{name: helperName, mode: 0o755,
		body: "#!/bin/sh\necho run >> \"$(dirname \"$0\")/runs.txt\"\necho 'error: out of memory' >&2\nexit 3\n"})
	helpers["test/any"] = fileOf("llama-x.tar.gz", failing)
	broken := &llama{dir: filepath.Join(t.TempDir(), "ai"), model: model, platform: "test/any",
		fetch: served{helpers["test/any"].URL: failing, model.File.URL: weights}.fetch}
	if err := broken.Install(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	_, err = broken.Complete(context.Background(), ask(Request{Text: "x"}))
	runs, _ := os.ReadFile(filepath.Join(filepath.Dir(broken.helper()), "runs.txt"))
	if err == nil || !strings.Contains(err.Error(), "error: out of memory") || string(runs) != "run\nrun\n" {
		t.Errorf("a helper that fails: %v, after %q", err, runs)
	}
}

// A computer for which llama.cpp has no helper is told so, not offered a download.
func TestNoHelperForThisComputer(t *testing.T) {
	l := &llama{dir: t.TempDir(), model: Models[0], platform: "darwin/amd64"}
	if status := l.Status(); status.State != Unavailable || status.Why == "" {
		t.Errorf("%+v", status)
	}
	if err := l.Install(context.Background(), nil); err == nil {
		t.Error("it installed")
	}
}

func TestProvidersAreLocal(t *testing.T) {
	all := Providers(t.TempDir(), nil)
	ids := []string{}
	for _, p := range all {
		info := p.Info()
		ids = append(ids, info.ID)
		if !info.Local || info.Name == "" || info.Note == "" {
			t.Errorf("%+v", info)
		}
	}
	got := strings.Join(ids, " ")
	if !strings.HasSuffix(got, "llama:qwen3-1.7b llama:qwen3-0.6b") {
		t.Errorf("the picker lists %s", got)
	}
	if rest := strings.TrimSuffix(got, "llama:qwen3-1.7b llama:qwen3-0.6b"); rest != "" && rest != "apple " {
		t.Errorf("the picker lists %s", got)
	}
}

func TestSize(t *testing.T) {
	for bytes, want := range map[int64]string{1107409472: "1.1 GB", 396705472: "397 MB", 17629551: "18 MB", 1125039023: "1.1 GB", 2048: "2 KB"} {
		if got := Size(bytes); got != want {
			t.Errorf("%d is written %s, not %s", bytes, got, want)
		}
	}
}

// A downloaded model can be deleted: its file goes, the model needs its
// download again, and the helper stays for as long as another model is there.
func TestAModelIsDeleted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ai")
	archive := tarball(t, entry{name: helperName, body: "#!/bin/sh\n", mode: 0o755})
	helpers["test/any"] = fileOf("llama-x.tar.gz", archive)
	defer delete(helpers, "test/any")
	files := served{helpers["test/any"].URL: archive}
	model := func(id string, weights []byte) *llama {
		of := Model{ID: id, Name: id, Template: chatML, File: fileOf(id+".gguf", weights)}
		files[of.File.URL] = weights
		return &llama{dir: dir, model: of, fetch: files.fetch, platform: "test/any"}
	}
	small, large := model("small", []byte("weights")), model("large", []byte("more weights"))

	if small.Kept() != 0 {
		t.Errorf("before its download the model keeps %d bytes", small.Kept())
	}
	if err := small.Remove(); err != nil {
		t.Errorf("deleting a model that is not there: %v", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("deleting a model that is not there made the folder")
	}
	for _, l := range []*llama{small, large} {
		if err := l.Install(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if small.Kept() != 7 || large.Kept() != 12 {
		t.Errorf("after the downloads the models keep %d and %d bytes", small.Kept(), large.Kept())
	}

	if err := small.Remove(); err != nil {
		t.Fatal(err)
	}
	status := small.Status()
	if small.Kept() != 0 || status.State != NeedsDownload || len(status.Download.Files) != 1 || status.Download.Files[0].Name != "small.gguf" {
		t.Errorf("after it was deleted: %d bytes, %+v", small.Kept(), status)
	}
	if got := listing(t, dir); got != "llama-"+LlamaBuild+" llama-"+LlamaBuild+"/"+helperName+" models models/large.gguf" {
		t.Errorf("with one model deleted the folder holds %s", got)
	}
	if large.Status().State != Ready {
		t.Errorf("the other model: %+v", large.Status())
	}

	// The helper goes with the last model: nothing is left that no model needs.
	if err := large.Remove(); err != nil {
		t.Fatal(err)
	}
	if got := listing(t, dir); got != "" {
		t.Errorf("with every model deleted the folder holds %s", got)
	}
	if status := large.Status(); status.State != NeedsDownload || len(status.Download.Files) != 2 {
		t.Errorf("after the last one was deleted: %+v", status)
	}

	// The models the app lists can be deleted; the system's own cannot.
	for _, p := range Providers(t.TempDir(), nil) {
		if _, kept := p.(Kept); kept != strings.HasPrefix(p.Info().ID, "llama:") {
			t.Errorf("%s: can be deleted: %v", p.Info().ID, kept)
		}
	}
}
