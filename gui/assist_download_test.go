package gui

import (
	"net/http"
	"os"
	"testing"
	"time"

	"brr/ai"
)

// TestRealDownload fetches a real model through the session, as a click on
// Download does, and asks it for rules. It needs the network and room for
// the model in the folder that BRR_AI_DOWNLOAD names (0.5 GB for the small
// one), so it is skipped unless that is set. BRR_AI_DOWNLOAD_MODEL names
// another model of ai.Models; BRR_AI_DOWNLOAD_ONLY=1 stops before the model
// is asked anything, so the helper that was fetched is not run.
func TestRealDownload(t *testing.T) {
	dir := os.Getenv("BRR_AI_DOWNLOAD")
	if dir == "" {
		t.Skip("set BRR_AI_DOWNLOAD to an empty folder to download a real model into it")
	}
	t.Setenv("BRR_AI_DIR", dir)
	name := os.Getenv("BRR_AI_DOWNLOAD_MODEL")
	if name == "" {
		name = "qwen3-0.6b"
	}
	id := "llama:" + name
	_, server, _, _ := session(t, "IMG_1.JPG", "IMG_2.JPG")

	entry := func() (AssistState, AssistModel) {
		var picker AssistState
		call(t, server, "/api/assist", nil, &picker)
		for _, model := range picker.Models {
			if model.ID == id {
				return picker, model
			}
		}
		t.Fatalf("the picker has no %s: %+v", id, picker.Models)
		return picker, AssistModel{}
	}
	_, model := entry()
	switch model.State {
	case ai.Ready:
		t.Logf("%s is in %s already: nothing to download", model.Name, dir)
	case ai.NeedsDownload:
		t.Logf("%s: a download of %s from %v", model.Name, model.Download, model.From)
		var job Install
		if status := call(t, server, "/api/assist/install", map[string]string{"model": id}, &job); status != http.StatusOK {
			t.Fatalf("the download did not start: status %d", status)
		}
		started, said := time.Now(), int64(-1)
		for deadline := started.Add(40 * time.Minute); ; time.Sleep(500 * time.Millisecond) {
			picker, now := entry()
			if job := picker.Install; job != nil {
				if job.Error != "" {
					t.Fatalf("the download failed after %s: %s", time.Since(started).Round(time.Second), job.Error)
				}
				if tenth := job.Done * 10 / max(job.Total, 1); tenth != said {
					said = tenth
					t.Logf("%s of %s after %s", ai.Size(job.Done), ai.Size(job.Total), time.Since(started).Round(time.Second))
				}
				if job.Running {
					if time.Now().After(deadline) {
						t.Fatal("the download did not end")
					}
					continue
				}
			}
			if now.State != ai.Ready {
				t.Fatalf("after the download the model is %s: %s", now.State, now.Why)
			}
			t.Logf("downloaded, checked and unpacked in %s", time.Since(started).Round(time.Second))
			break
		}
	default:
		t.Fatalf("%s cannot be used here: %s", model.Name, model.Why)
	}

	if os.Getenv("BRR_AI_DOWNLOAD_ONLY") != "" {
		return
	}
	var got Proposal
	started := time.Now()
	if status := call(t, server, "/api/assist/suggest", ask{"add the prefix new_", id}, &got); status != http.StatusOK {
		var refusal map[string]string
		call(t, server, "/api/assist/suggest", ask{"add the prefix new_", id}, &refusal)
		t.Fatalf("the model did not answer: status %d, %v", status, refusal)
	}
	t.Logf("asked for a prefix, it proposed in %s: %s", time.Since(started).Round(100*time.Millisecond), proposed(got))
	if proposed(got) != "IMG_1.JPG>new_IMG_1.JPG IMG_2.JPG>new_IMG_2.JPG" {
		t.Errorf("the proposal: %s; %+v", proposed(got), got.Rules)
	}
}
