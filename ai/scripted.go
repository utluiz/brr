package ai

import (
	"context"
	"errors"
	"sync"
)

// Scripted is a stand-in for a model: it gives the answers it was given,
// in turn, and the last one again after that. The tests and the check of
// the window use it, so neither needs a model or a download.
type Scripted struct {
	ID, Name string
	Answers  []string
	// Named holds the answer to a prompt of a name, such as "pattern": a
	// prompt that has one there gets it, whatever Answers holds.
	Named map[string]string
	// Download, if set, is what the stand-in claims to need first:
	// Install then makes it ready, without fetching anything.
	Download *Download
	// Fails, if set, is what Complete answers with instead.
	Fails error
	// NotSetUp, if set, is why the stand-in cannot be used and what the
	// user can do about it, until SetUp is called.
	NotSetUp *Status
	// NotRemoved, if set, is what Remove answers with instead of removing.
	NotRemoved error

	mu        sync.Mutex
	installed bool
	setUp     bool
	asked     []Prompt
}

// SetUp does what NotSetUp asks for: the stand-in can be used from then on.
func (s *Scripted) SetUp() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setUp = true
}

func (s *Scripted) Info() Info {
	return Info{ID: s.ID, Name: s.Name, Local: true, Note: "A stand-in for a model."}
}

func (s *Scripted) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.NotSetUp != nil && !s.setUp {
		return Status{State: Unavailable, Why: s.NotSetUp.Why, Fix: s.NotSetUp.Fix}
	}
	if s.Download != nil && !s.installed {
		return Status{State: NeedsDownload, Download: s.Download}
	}
	return Status{State: Ready}
}

func (s *Scripted) Install(ctx context.Context, progress func(done, total int64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Download != nil && progress != nil {
		progress(s.Download.Bytes, s.Download.Bytes)
	}
	s.installed = true
	return nil
}

// Kept is what the stand-in claims to keep on this computer: its
// download, once that was made.
func (s *Scripted) Kept() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Download != nil && s.installed {
		return s.Download.Bytes
	}
	return 0
}

// Remove undoes Install: the stand-in needs its download again.
func (s *Scripted) Remove() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.NotRemoved != nil {
		return s.NotRemoved
	}
	s.installed = false
	return nil
}

func (s *Scripted) Complete(ctx context.Context, prompt Prompt) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Download != nil && !s.installed {
		return "", errors.New("The model is not downloaded yet.")
	}
	s.asked = append(s.asked, prompt)
	if s.Fails != nil {
		return "", s.Fails
	}
	if answer, ok := s.Named[prompt.Name]; ok {
		return answer, nil
	}
	if len(s.Answers) == 0 {
		return "", errors.New("The stand-in has no answer.")
	}
	return s.Answers[min(len(s.asked), len(s.Answers))-1], nil
}

// Asked returns the prompts the stand-in was given so far.
func (s *Scripted) Asked() []Prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Prompt(nil), s.asked...)
}
