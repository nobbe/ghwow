package progress

import (
	"context"
	"testing"
)

func TestReportsReachTheFunctionInTheContext(t *testing.T) {
	var got []string
	ctx := With(context.Background(), func(stage string, done, total int64) { got = append(got, stage) })
	Report(ctx, "Downloading", 1, 2)
	Report(context.Background(), "nobody listens", 0, 0)
	if len(got) != 1 || got[0] != "Downloading" {
		t.Fatalf("%v", got)
	}
}
