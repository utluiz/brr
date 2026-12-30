package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"brr/core"
	"brr/platform"
)

// The system's reader of text in pictures, as the engine asks for one: it
// reads the page numbers of scanned pages with it.
//
// The system has two readings. The quick one is made here, in the window's
// own process. The careful one is made by a process of its own, which is
// this program started with --read-text and kept for the readings that
// follow. On a Mac whose reader has rested for a few minutes, the careful
// reading takes about half a minute to start; in a process that has made a
// quick reading by then, that start can fail, and every careful reading of
// that process fails after it. A process that makes careful readings only
// starts well, and one that failed all the same is put away for a new one.

// textReader is the system's reader of text in pictures. well is the
// slower and better of its two readings.
func textReader(well bool) core.TextReader {
	read := func(path string, parts []platform.Part) (platform.Text, error) {
		return platform.ReadText(path, parts, false)
	}
	if well {
		read = (&carefulText{}).read
	}
	return func(_ context.Context, path string, parts []core.Part) (core.TextRead, error) {
		asked := make([]platform.Part, len(parts))
		for i, part := range parts {
			asked[i] = platform.Part(part)
		}
		text, err := read(path, asked)
		if err != nil {
			return core.TextRead{}, err
		}
		out := core.TextRead{Width: text.Width, Height: text.Height, Parts: make([][]core.TextLine, len(text.Parts))}
		for i, lines := range text.Parts {
			for _, line := range lines {
				out.Parts[i] = append(out.Parts[i], core.TextLine(line))
			}
		}
		return out, nil
	}
}

// textAsk is what the window asks the process of the careful readings,
// and textAnswer what that says: each is one line of JSON.
type textAsk struct {
	Path  string          `json:"path"`
	Parts []platform.Part `json:"parts"`
}

type textAnswer struct {
	Text  platform.Text `json:"text"`
	Error string        `json:"error,omitempty"`
}

// readTextFor is the process of the careful readings: it reads the
// pictures it is asked for, one after the other, until nothing more is
// asked. The window that started it asks on its standard input, which
// ends with the window.
func readTextFor(in io.Reader, out io.Writer) {
	asks, answers := json.NewDecoder(in), json.NewEncoder(out)
	for {
		var ask textAsk
		if asks.Decode(&ask) != nil {
			return
		}
		var answer textAnswer
		text, err := platform.ReadText(ask.Path, ask.Parts, true)
		if err != nil {
			answer.Error = err.Error()
		} else {
			answer.Text = text
		}
		if answers.Encode(answer) != nil {
			return
		}
	}
}

// carefulRests is how long the process of the careful readings is kept
// after its last one: it holds what the system loaded for them.
// carefulWaits is how long no careful reading is tried after one failed in
// two processes, each of which may have taken its half minute to start: the
// pages keep what the quick reading found.
const (
	carefulRests = time.Minute
	carefulWaits = 10 * time.Minute
)

var errNoCarefulText = errors.New("the careful reading failed a moment ago")

// carefulText asks a process of its own for the careful readings, one at a
// time: the system gains nothing from several at once.
type carefulText struct {
	mu      sync.Mutex
	run     *exec.Cmd
	in      io.Closer
	asks    *json.Encoder
	answers *json.Decoder
	rest    *time.Timer
	failed  time.Time // when a reading last failed in two processes
}

// read makes one careful reading. A process that fails is put away, and
// the reading is tried once more with a new one.
func (c *carefulText) read(path string, parts []platform.Part) (text platform.Text, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.failed.IsZero() && time.Since(c.failed) < carefulWaits {
		return platform.Text{}, errNoCarefulText
	}
	if c.rest != nil {
		c.rest.Stop()
	}
	for range 2 {
		if text, err = c.ask(path, parts); err == nil {
			c.rest = time.AfterFunc(carefulRests, func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				c.end()
			})
			return text, nil
		}
		c.end()
	}
	c.failed = time.Now()
	return platform.Text{}, err
}

// ask starts the process if there is none, and asks it for one reading.
func (c *carefulText) ask(path string, parts []platform.Part) (platform.Text, error) {
	if c.run == nil {
		self, err := os.Executable()
		if err != nil {
			return platform.Text{}, err
		}
		run := exec.Command(self, "--read-text")
		in, err := run.StdinPipe()
		if err != nil {
			return platform.Text{}, err
		}
		out, err := run.StdoutPipe()
		if err != nil {
			return platform.Text{}, err
		}
		if err := run.Start(); err != nil {
			return platform.Text{}, err
		}
		c.run, c.in, c.asks, c.answers = run, in, json.NewEncoder(in), json.NewDecoder(out)
	}
	if err := c.asks.Encode(textAsk{Path: path, Parts: parts}); err != nil {
		return platform.Text{}, err
	}
	var answer textAnswer
	if err := c.answers.Decode(&answer); err != nil {
		return platform.Text{}, err
	}
	if answer.Error != "" {
		return platform.Text{}, errors.New(answer.Error)
	}
	return answer.Text, nil
}

// end puts the process away.
func (c *carefulText) end() {
	if c.run == nil {
		return
	}
	run := c.run
	c.run = nil
	_ = c.in.Close()
	_ = run.Process.Kill()
	go func() { _ = run.Wait() }() // it was killed: how it ended says nothing
}
