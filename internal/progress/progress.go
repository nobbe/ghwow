// Package progress lets slow work tell whoever is waiting how far it has come, without the code in
// between having to know: the caller puts a function in the context, and the download or the
// install reports to it.
package progress

import "context"

// Func is told the stage of the work ("Downloading", "Unpacking", "Installing"), how much is done
// and how much there will be in all; total is 0 when that is not known. It is called one at a time
// and the amount done only grows within a stage, but not necessarily from the goroutine that asked.
type Func func(stage string, done, total int64)

type key struct{}

// With returns a context that reports to f.
func With(ctx context.Context, f Func) context.Context { return context.WithValue(ctx, key{}, f) }

// Report tells the function in ctx, if there is one.
func Report(ctx context.Context, stage string, done, total int64) {
	if f, ok := ctx.Value(key{}).(Func); ok && f != nil {
		f(stage, done, total)
	}
}
