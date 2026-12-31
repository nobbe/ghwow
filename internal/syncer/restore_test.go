package syncer

import "testing"

func TestAfterARemovedClientTheTargetWins(t *testing.T) {
	local := map[string]file{"a": {Data: []byte("fresh"), MTime: 2}}
	remote := map[string]file{"a": {Data: []byte("synced"), MTime: 1}}
	p := decide(local, remote, map[string]string{Restore: "1"})
	if len(p.pull) != 1 || len(p.push) != 0 || len(p.remoteWon) != 1 {
		t.Fatalf("%+v", p)
	}
}
