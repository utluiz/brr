package ai

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
)

// The local model: a model file, run by llama.cpp's own program as a
// helper process. Neither is part of the app. Both are downloaded the
// first time the model is chosen, after the user agreed (D20), and are
// kept in the "ai" folder of the state folder:
//
//	ai/llama-b13368/…        the helper, unpacked
//	ai/models/<file>.gguf    the model files
//
// The helper is started for one request and ends with it: nothing
// listens on a port, nothing stays in memory, and a helper cannot be
// left behind. It is llama.cpp's one-shot tool, llama-completion, which
// is what the accuracy test ran. The model is loaded for every request,
// which takes about a second.

// llama is one model file run by the llama.cpp helper.
type llama struct {
	dir   string // the "ai" folder
	model Model
	fetch Fetcher
	// platform is the system and processor the helper is for.
	platform string
	// plain is set once the helper only ran without the graphics
	// processor: the next request does not try it again.
	plain atomic.Bool
}

const helperName = "llama-completion"

func (l *llama) Info() Info {
	return Info{ID: "llama:" + l.model.ID, Name: l.model.Name, Local: true,
		Note: l.model.Note + " Runs on this computer: " + Size(l.model.File.Bytes) + ", downloaded once."}
}

func (l *llama) helperDir() string { return filepath.Join(l.dir, "llama-"+LlamaBuild) }
func (l *llama) modelPath() string { return filepath.Join(l.dir, "models", l.model.File.Name) }

// helper finds the helper program in its folder, however the archive
// laid it out: the one for macOS has a folder inside, the ones for
// Windows have none.
func (l *llama) helper() string {
	name := helperName
	if strings.HasPrefix(l.platform, "windows/") {
		name += ".exe"
	}
	found := ""
	_ = filepath.WalkDir(l.helperDir(), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && entry.Name() == name {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// missing lists what is still to download.
func (l *llama) missing() []File {
	var out []File
	if l.helper() == "" {
		out = append(out, helpers[l.platform])
	}
	// The size is checked, not the checksum: that was checked when the
	// file arrived, and reading a gigabyte takes seconds.
	if info, err := os.Stat(l.modelPath()); err != nil || info.Size() != l.model.File.Bytes {
		out = append(out, l.model.File)
	}
	return out
}

func (l *llama) Status() Status {
	if _, ok := helpers[l.platform]; !ok {
		return Status{State: Unavailable, Why: "llama.cpp has no ready-made helper for this kind of computer."}
	}
	missing := l.missing()
	if len(missing) == 0 {
		return Status{State: Ready}
	}
	need := &Download{Files: missing}
	for _, f := range missing {
		need.Bytes += f.Bytes
	}
	return Status{State: NeedsDownload, Download: need}
}

// Kept is the size of the model file on this computer. The helper is not
// counted: the other models run with it too.
func (l *llama) Kept() int64 {
	if info, err := os.Stat(l.modelPath()); err == nil && info.Mode().IsRegular() {
		return info.Size()
	}
	return 0
}

// Remove deletes the model file. The helper goes with the last model
// file, so that the folder holds nothing that no model needs.
func (l *llama) Remove() error {
	if err := os.Remove(l.modelPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	models := filepath.Dir(l.modelPath())
	if left, _ := os.ReadDir(models); len(left) == 0 {
		_ = os.Remove(models)
		_ = os.RemoveAll(l.helperDir())
	}
	return nil
}

func (l *llama) Install(ctx context.Context, progress func(done, total int64)) error {
	status := l.Status()
	if status.State != NeedsDownload {
		if status.State == Ready {
			return nil
		}
		return errors.New(status.Why)
	}
	var done int64
	count := func(n int64) {
		done += n
		if progress != nil {
			progress(done, status.Download.Bytes)
		}
	}
	for _, f := range status.Download.Files {
		if f.Name == l.model.File.Name {
			if err := download(ctx, l.fetch, f, l.modelPath(), count); err != nil {
				return err
			}
			continue
		}
		// The helper: unpacked beside its folder, then moved there, so a
		// folder that is there is a whole one.
		archive := filepath.Join(l.dir, f.Name)
		if err := download(ctx, l.fetch, f, archive, count); err != nil {
			return err
		}
		unpacked := l.helperDir() + ".new"
		_ = os.RemoveAll(unpacked)
		err := unpack(archive, unpacked)
		_ = os.Remove(archive)
		if err == nil {
			_ = os.RemoveAll(l.helperDir())
			err = os.Rename(unpacked, l.helperDir())
		}
		if err != nil {
			_ = os.RemoveAll(unpacked)
			return fmt.Errorf("the helper could not be unpacked: %w", err)
		}
	}
	if left := l.missing(); len(left) > 0 {
		return fmt.Errorf("%s is still missing after the download", left[0].Name)
	}
	return nil
}

// contextSize is how many tokens the helper keeps in view: the prompt is
// about 1,000, and more with twenty long names. Set here because the
// default takes the model's own, far larger size, and with it more memory.
//
// The batch is as large as the context, so the prompt is always read in
// one go: this build of the helper answers with nothing when a prompt of
// more than 1,024 tokens comes in batches of 512 (found on both models).
const contextSize = 4096

func (l *llama) Complete(ctx context.Context, prompt Prompt) (string, error) {
	helper := l.helper()
	if helper == "" || len(l.missing()) > 0 {
		return "", errors.New("The model is not downloaded yet.")
	}
	work, err := os.MkdirTemp("", "brr-ai-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	promptFile, schemaFile := filepath.Join(work, "prompt.txt"), filepath.Join(work, "schema.json")
	if err := os.WriteFile(promptFile, []byte(written(l.model.Template, prompt.Messages)), 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(schemaFile, prompt.Schema, 0o600); err != nil {
		return "", err
	}
	limit := prompt.MaxTokens
	if limit <= 0 {
		limit = maxTokens
	}
	args := []string{"-m", l.modelPath(), "-f", promptFile, "-jf", schemaFile,
		"-no-cnv", "--no-display-prompt", "--simple-io", "--no-warmup",
		"-n", strconv.Itoa(limit), "--temp", "0", "--seed", "1",
		// Less memory: a small context, and no repacking of the weights.
		"-c", strconv.Itoa(contextSize), "-b", strconv.Itoa(contextSize), "-nr", "--offline"}
	var out string
	failure := errors.New("not tried")
	if !l.plain.Load() {
		out, failure = run(ctx, helper, args)
	}
	if failure != nil && ctx.Err() == nil {
		// The graphics processor may be out of reach or out of memory: the
		// processor alone is slower, and always there.
		if out, failure = run(ctx, helper, append(args, "-dev", "none")); failure == nil {
			l.plain.Store(true)
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if failure != nil {
		return "", failure
	}
	return out, nil
}

// run starts the helper and waits for its answer.
func run(ctx context.Context, helper string, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, helper, args...)
	cmd.Dir = filepath.Dir(helper)
	var out, log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &log
	background(cmd)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("The model's helper stopped: %s", lastLine(log.String(), err.Error()))
	}
	return out.String(), nil
}

// lastLine is the last line of a program's log that says something, or
// else a fallback.
func lastLine(log, fallback string) string {
	lines := strings.Split(strings.TrimSpace(log), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			if len(line) > 300 {
				line = line[:300]
			}
			return line
		}
	}
	return fallback
}

// written is a prompt as the helper reads it: the turns in the model's
// own notation, ending where its answer begins.
func written(template string, turns []Message) string {
	var b strings.Builder
	for _, turn := range turns {
		b.WriteString("<|im_start|>" + turn.Role + "\n" + turn.Content + "<|im_end|>\n")
	}
	b.WriteString("<|im_start|>assistant\n")
	if template == chatML {
		// What a Qwen model writes first when it is told not to think.
		b.WriteString("<think>\n\n</think>\n\n")
	}
	return b.String()
}

// Size writes a number of bytes as a person reads it: 18 MB, 1.1 GB.
func Size(bytes int64) string {
	switch {
	case bytes >= 950_000_000:
		return strconv.FormatFloat(float64(bytes)/1e9, 'f', 1, 64) + " GB"
	case bytes >= 1_000_000:
		return strconv.FormatFloat(float64(bytes)/1e6, 'f', 0, 64) + " MB"
	}
	return strconv.FormatInt(max(bytes/1000, 1), 10) + " KB"
}

// Dir is the folder the local models are kept in: "ai" in the state
// folder, or the folder BRR_AI_DIR names.
func Dir(stateDir string) string {
	if dir := os.Getenv("BRR_AI_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(stateDir, "ai")
}

// Providers lists the models the picker shows, in its order: the
// system's own model, where this computer has one, then the ones that
// llama.cpp runs. dir is where those are kept; fetch downloads them, and
// may be nil for a program that only uses what is there.
func Providers(dir string, fetch Fetcher) []Provider {
	var out []Provider
	if own := system(); own != nil {
		out = append(out, own)
	}
	for _, model := range Models {
		out = append(out, &llama{dir: dir, model: model, fetch: fetch, platform: runtime.GOOS + "/" + runtime.GOARCH})
	}
	return out
}
