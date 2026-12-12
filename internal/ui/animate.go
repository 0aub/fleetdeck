package ui

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Animate reports whether small animations may run: colors on, a real
// terminal, not in CI, and FLEETDECK_NO_ANIMATION unset.
func Animate() bool {
	if !Enabled || !IsTerminal(os.Stdout) {
		return false
	}
	if os.Getenv("CI") != "" || os.Getenv("FLEETDECK_NO_ANIMATION") != "" {
		return false
	}
	return true
}

// RevealBanner draws the banner sweeping in from left to right in about 0.4
// seconds, then the tagline. Without animation it just prints it.
func RevealBanner(w io.Writer, version string) {
	if !Animate() {
		PrintBanner(w, version)
		return
	}
	width := Width()
	cols := BannerWidth(width)
	const frames = 14
	fmt.Fprint(w, "\x1b[?25l") // hide cursor
	defer fmt.Fprint(w, "\x1b[?25h")
	var n int
	for f := 1; f <= frames; f++ {
		visible := cols * f / frames
		lines := BannerLines(width, visible)
		if f > 1 {
			fmt.Fprintf(w, "\x1b[%dA", n) // back to the top of the banner
		}
		for _, l := range lines {
			fmt.Fprint(w, "\x1b[2K", l, "\n")
		}
		n = len(lines)
		time.Sleep(28 * time.Millisecond)
	}
	fmt.Fprintln(w, taglineLine(width, version))
}

// Spinner shows a small spinner with a label while a slow step runs.
type Spinner struct {
	mu     sync.Mutex
	label  string
	stop   chan struct{}
	done   chan struct{}
	active bool
}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// StartSpinner starts a spinner with label. Without animation it prints the
// label once and returns.
func StartSpinner(label string) *Spinner {
	s := &Spinner{label: label}
	if !Animate() {
		return s
	}
	s.active = true
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(s.done)
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			s.mu.Lock()
			fmt.Fprintf(os.Stdout, "\r\x1b[2K  %s %s", Fg(AccentA, spinFrames[i%len(spinFrames)]), s.label)
			s.mu.Unlock()
			select {
			case <-s.stop:
				return
			case <-t.C:
			}
		}
	}()
	return s
}

// Update changes the spinner's label.
func (s *Spinner) Update(label string) {
	s.mu.Lock()
	s.label = label
	s.mu.Unlock()
}

// Done stops the spinner and prints a final line: a green check when ok,
// a red cross otherwise.
func (s *Spinner) Done(ok bool, label string) {
	if s.active {
		close(s.stop)
		<-s.done
		fmt.Fprint(os.Stdout, "\r\x1b[2K")
	}
	mark := Fg(Green, "✓")
	if !ok {
		mark = Fg(Red, "✗")
	}
	fmt.Fprintf(os.Stdout, "  %s %s\n", mark, label)
}
