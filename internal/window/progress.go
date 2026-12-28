//go:build gui

package window

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/progress"
)

// progressState is how far what the window is busy with has come.
type progressState struct {
	stage       string
	done, total int64 // total is 0 when it is not known
}

// megabytes says a size the way a person reads it.
func megabytes(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)>>10)
}

// text is the line over the bar: the stage, and how much of it is done when that is known.
func (p progressState) text() string {
	switch {
	case p.total > 0:
		return fmt.Sprintf("%s: %s of %s", p.stage, megabytes(p.done), megabytes(p.total))
	case p.done > 0:
		return fmt.Sprintf("%s: %s", p.stage, megabytes(p.done))
	}
	return p.stage
}

// fraction is how much is done, and whether that is known.
func (p progressState) fraction() (float32, bool) {
	if p.total <= 0 {
		return 0, false
	}
	return float32(p.done) / float32(p.total), true
}

// busyBar is the bar under the lists while something is going on. It is shown for everything that
// takes time: a download fills it, the rest keeps it moving.
func (w *window) busyBar() ui.View {
	frac, known := w.prog.fraction()
	var parts []ui.View
	if w.prog.stage != "" { // before that the line under the bar says what is going on
		parts = append(parts, ui.Label(w.prog.text()).Style(modern.MutedText))
	}
	parts = append(parts, wui.ProgressBar(frac).Indeterminate(!known))
	return ui.VBox(parts...).Spacing(4).CrossAlign(layout.CrossStretch).Visible(w.busy)
}

// begin logs the start of a piece of work and returns a context that carries its progress to the
// window, and a function to call when it ends (with its error, if any). It is called on the
// worker's goroutine.
func (w *window) begin(ctx context.Context, what string) (context.Context, func(error)) {
	start := time.Now()
	log := w.svc.Log
	log.Printf("%s: start", what)
	var mu sync.Mutex
	var stage string
	var last time.Time
	ctx = progress.With(ctx, func(st string, done, total int64) {
		mu.Lock()
		changed := st != stage
		stage = st
		post := changed || time.Since(last) >= 100*time.Millisecond
		if post {
			last = time.Now()
		}
		mu.Unlock()
		if changed {
			log.Printf("%s: %s, %s, after %s", what, st, sizeText(total), time.Since(start).Round(time.Millisecond))
		}
		if post {
			w.app.Post(func() {
				w.prog = progressState{stage: st, done: done, total: total}
				w.app.RequestUpdate()
			})
		}
	})
	return ctx, func(err error) {
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			log.Printf("%s: failed after %s: %s", what, took, firstLine(err))
			return
		}
		log.Printf("%s: done in %s", what, took)
	}
}

func sizeText(total int64) string {
	if total <= 0 {
		return "size not known"
	}
	return megabytes(total)
}

func firstLine(err error) string {
	s := err.Error()
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}
