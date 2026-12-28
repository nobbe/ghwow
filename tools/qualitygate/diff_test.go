// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"reflect"
	"testing"
)

func TestParseAddedLines(t *testing.T) {
	diff := `diff --git a/x.go b/x.go
index 1..2 100644
--- a/x.go
+++ b/x.go
@@ -3 +3,2 @@ func a() {
-	old
+	new1
+	new2
@@ -10,2 +11,0 @@ func b() {
-	gone
-	gone
@@ -20,0 +20 @@
+	added
diff --git a/y.go b/y.go
new file mode 100644
--- /dev/null
+++ b/y.go
@@ -0,0 +1,3 @@
+package y
+
+func c() {}
`
	got := parseAddedLines(diff)
	want := map[string]lineSet{
		"x.go": {3: true, 4: true, 20: true},
		"y.go": {1: true, 2: true, 3: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseAddedLines = %v, want %v", got, want)
	}
}

func TestLineSetOverlaps(t *testing.T) {
	s := lineSet{5: true, 9: true}
	if !s.overlaps(1, 5) || !s.overlaps(9, 12) || s.overlaps(6, 8) {
		t.Error("overlaps: wrong range intersection")
	}
}

func TestHunkNewRange_Malformed(t *testing.T) {
	if s, c := hunkNewRange("@@"); s != 0 || c != 0 {
		t.Errorf("malformed header gave %d,%d", s, c)
	}
}
