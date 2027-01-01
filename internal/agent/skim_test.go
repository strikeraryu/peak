package agent

import (
	"strings"
	"testing"

	"github.com/strikeraryu/peak/internal/diff"
	"github.com/strikeraryu/peak/internal/session"
)

// Quick look keeps what needs no reading, docs, and small changes (the
// agent's call); a big code change goes back into the review order, next
// to its folder. Files that only touch imports or comments move to Quick
// look by themselves.
func TestCheckSkim(t *testing.T) {
	big := ""
	for i := 0; i < 40; i++ {
		big += "+line()\n"
	}
	files, err := diff.Parse(`diff --git a/src/agent/Agent.ts b/src/agent/Agent.ts
index 1..2 100644
--- a/src/agent/Agent.ts
+++ b/src/agent/Agent.ts
@@ -1,1 +1,41 @@
 a
` + big + `diff --git a/src/agent/Run.ts b/src/agent/Run.ts
index 1..2 100644
--- a/src/agent/Run.ts
+++ b/src/agent/Run.ts
@@ -1 +1 @@
-x = 1
+x  =  1
diff --git a/vault b/vault
index e806189..fc89f8e 160000
--- a/vault
+++ b/vault
@@ -1 +1 @@
-Subproject commit e806189f6bcf7d16f0ba86a6bfa02ee3f0e709bd
+Subproject commit fc89f8e8183d0995dd6eae49a6900c6c5f312b2d
diff --git a/go.sum b/go.sum
index 1..2 100644
--- a/go.sum
+++ b/go.sum
@@ -1 +1 @@
-a v1
+a v2
diff --git a/src/main.ts b/src/main.ts
index 1..2 100644
--- a/src/main.ts
+++ b/src/main.ts
@@ -1 +1 @@
-old()
+new()
diff --git a/src/imports.ts b/src/imports.ts
index 1..2 100644
--- a/src/imports.ts
+++ b/src/imports.ts
@@ -1,2 +1,2 @@
-import { a } from "./a";
+import { a, b } from "./a";
 run()
diff --git a/src/notes.go b/src/notes.go
index 1..2 100644
--- a/src/notes.go
+++ b/src/notes.go
@@ -1,2 +1,2 @@
-// old words
+// new words
 x := 1
diff --git a/src/ptr.go b/src/ptr.go
index 1..2 100644
--- a/src/ptr.go
+++ b/src/ptr.go
@@ -1 +1 @@
-*p = 1
+*p = 2
`)
	if err != nil {
		t.Fatal(err)
	}
	pr := &session.AssistPR{
		Order: []session.AssistStep{
			{Title: "Start", Files: []string{"src/main.ts", "src/imports.ts", "src/ptr.go"}},
			{Title: "Agent", Files: []string{"src/agent/Other.ts"}},
			{Title: "Words", Files: []string{"src/notes.go"}},
		},
		Skim: []session.AssistSkim{
			{Path: "src/agent/Agent.ts", Why: "adds report types"},
			{Path: "src/agent/Run.ts", Why: "formatting"},
			{Path: "vault", Why: "submodule bump"},
			{Path: "go.sum", Why: "lock file"},
		},
	}
	CheckSkim(pr, files)
	var kept []string
	for _, x := range pr.Skim {
		kept = append(kept, x.Path+" ("+x.Why+")")
	}
	if got := strings.Join(kept, ", "); got != "src/agent/Run.ts (formatting), vault (submodule bump), go.sum (lock file), src/imports.ts (imports only), src/notes.go (comments only)" {
		t.Fatalf("Quick look: %s", got)
	}
	if got := strings.Join(pr.Order[1].Files, ","); got != "src/agent/Other.ts,src/agent/Agent.ts" {
		t.Fatalf("a big change goes back next to its folder: %+v", pr.Order)
	}
	if got := strings.Join(pr.Order[0].Files, ","); got != "src/main.ts,src/ptr.go" {
		t.Fatalf("code stays in the order: %+v", pr.Order)
	}
	if len(pr.Order) != 2 {
		t.Fatalf("a step left empty is dropped: %+v", pr.Order)
	}
}
