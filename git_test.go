package main

import (
	"os"
	"strings"
	"testing"
)

func mustGit(t *testing.T, args ...string) string {
	t.Helper()
	out, err := git(args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(out)
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitAll(t *testing.T, msg string) string {
	t.Helper()
	mustGit(t, "add", "-A")
	mustGit(t, "-c", "user.name=test", "-c", "user.email=test@test",
		"commit", "-q", "-m", msg)
	return mustGit(t, "rev-parse", "HEAD")
}

// TestNormalizeCancelsBaseChurn checks the core property: after the target
// branch moves and the author rebases, the incremental diff contains only the
// author's new change. It contains neither base churn nor the change that was
// already reviewed.
func TestNormalizeCancelsBaseChurn(t *testing.T) {
	t.Chdir(t.TempDir())
	mustGit(t, "init", "-q", "-b", "main")

	writeFile(t, "a.txt", "one\ntwo\nthree\n")
	baseT := commitAll(t, "base")

	mustGit(t, "checkout", "-q", "-b", "pr")
	writeFile(t, "a.txt", "one\ntwo-changed\nthree\n")
	headT := commitAll(t, "pr change reviewed at T")

	mustGit(t, "checkout", "-q", "main")
	writeFile(t, "churn.txt", "unrelated base churn\n")
	baseNow := commitAll(t, "base moves")

	mustGit(t, "checkout", "-q", "-b", "pr-rebased")
	writeFile(t, "a.txt", "one\ntwo-changed\nthree-new\n")
	headNow := commitAll(t, "rebased with one new change")

	tree, conflicts, err := normalize(headT, baseT, baseNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("unexpected conflicts: %v", conflicts)
	}

	diff, err := incrementalDiff(tree, headNow, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff, "churn") {
		t.Errorf("diff leaks base churn:\n%s", diff)
	}
	if strings.Contains(diff, "+two-changed") {
		t.Errorf("diff re-shows the already-reviewed change:\n%s", diff)
	}
	if !strings.Contains(diff, "-three\n") || !strings.Contains(diff, "+three-new") {
		t.Errorf("diff misses the new change:\n%s", diff)
	}
}

// TestNormalizeNoChanges checks that a pure rebase produces an empty
// incremental diff.
func TestNormalizeNoChanges(t *testing.T) {
	t.Chdir(t.TempDir())
	mustGit(t, "init", "-q", "-b", "main")

	writeFile(t, "a.txt", "one\ntwo\nthree\n")
	baseT := commitAll(t, "base")

	mustGit(t, "checkout", "-q", "-b", "pr")
	writeFile(t, "a.txt", "one\ntwo-changed\nthree\n")
	headT := commitAll(t, "pr change")

	mustGit(t, "checkout", "-q", "main")
	writeFile(t, "churn.txt", "unrelated\n")
	baseNow := commitAll(t, "base moves")

	mustGit(t, "checkout", "-q", "-b", "pr-rebased")
	writeFile(t, "a.txt", "one\ntwo-changed\nthree\n")
	headNow := commitAll(t, "pure rebase, same content")

	tree, _, err := normalize(headT, baseT, baseNow)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := incrementalDiff(tree, headNow, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(diff) != "" {
		t.Errorf("expected empty diff, got:\n%s", diff)
	}
}

func TestRelocate(t *testing.T) {
	t.Chdir(t.TempDir())
	mustGit(t, "init", "-q", "-b", "main")

	writeFile(t, "a.txt", "alpha\nbeta\ngamma\n")
	c1 := commitAll(t, "v1")

	writeFile(t, "a.txt", "inserted\nalpha\nbeta\ngamma\n")
	c2 := commitAll(t, "v2 inserts a line above")

	cache := map[lmKey]lmVal{}
	path, line, ok := relocate(c1, c2, "a.txt", 2, cache)
	if !ok || path != "a.txt" || line != 3 {
		t.Errorf("beta should move from line 2 to 3, got %q %d %v", path, line, ok)
	}

	writeFile(t, "a.txt", "inserted\nalpha\nBETA\ngamma\n")
	c3 := commitAll(t, "v3 rewrites beta")
	if _, _, ok := relocate(c1, c3, "a.txt", 2, map[lmKey]lmVal{}); ok {
		t.Error("a rewritten line must not relocate")
	}

	mustGit(t, "mv", "a.txt", "b.txt")
	c4 := commitAll(t, "v4 renames the file")
	path, line, ok = relocate(c2, c4, "a.txt", 4, map[lmKey]lmVal{})
	if !ok || path != "b.txt" || line != 4 {
		t.Errorf("gamma should follow the rename, got %q %d %v", path, line, ok)
	}
}

func TestRemoteForRepo(t *testing.T) {
	t.Chdir(t.TempDir())
	mustGit(t, "init", "-q")
	mustGit(t, "remote", "add", "origin", "git@github.com:me/fork.git")
	mustGit(t, "remote", "add", "upstream", "https://github.com/acme/base.git")

	if got := remoteForRepo("acme/base"); got != "upstream" {
		t.Errorf("remoteForRepo(base) = %q, want upstream", got)
	}
	if got := remoteForRepo("me/fork"); got != "origin" {
		t.Errorf("remoteForRepo(fork) = %q, want origin", got)
	}
	if got := remoteForRepo("no/match"); got != "" {
		t.Errorf("remoteForRepo(no match) = %q, want empty", got)
	}
	// resolveRemote falls back to origin when nothing matches.
	if got := resolveRemote("", "no/match"); got != "origin" {
		t.Errorf("resolveRemote fallback = %q, want origin", got)
	}
}

func TestParseDiff(t *testing.T) {
	diff := `diff --git a/x.txt b/x.txt
index 000..111 100644
--- a/x.txt
+++ b/x.txt
@@ -1,3 +1,3 @@
 one
-two
+TWO
 three
diff --git a/old.txt b/new.txt
similarity index 90%
rename from old.txt
rename to new.txt
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
--- a/gone.txt
+++ /dev/null
@@ -1,1 +0,0 @@
-bye
`
	files := parseDiff(diff)
	if len(files) != 3 {
		t.Fatalf("expected 3 files, got %d", len(files))
	}

	f := files[0]
	if f.Path != "x.txt" || f.Status != "modified" || len(f.Hunks) != 1 {
		t.Fatalf("bad first file: %+v", f)
	}
	want := []diffLine{
		{"ctx", 1, 1, "one"},
		{"del", 2, 0, "two"},
		{"add", 0, 2, "TWO"},
		{"ctx", 3, 3, "three"},
	}
	got := f.Hunks[0].Lines
	if len(got) != len(want) {
		t.Fatalf("expected %d lines, got %d: %+v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: got %+v, want %+v", i, got[i], want[i])
		}
	}

	if files[1].Status != "renamed" || files[1].OldPath != "old.txt" || files[1].Path != "new.txt" {
		t.Errorf("bad rename parse: %+v", files[1])
	}
	if files[2].Status != "deleted" || files[2].Path != "gone.txt" {
		t.Errorf("bad delete parse: %+v", files[2])
	}
}

func TestMatches(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"package-lock.json", true},
		{"sub/dir/yarn.lock", true},
		{"go.sum", true},
		{"api/types.generated.ts", true},
		{"proto/msg.pb.go", true},
		{"main.go", false},
		{"src/app.ts", false},
	}
	for _, c := range cases {
		if got := matches(c.path, defaultExcludes); got != c.want {
			t.Errorf("matches(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func threadOfOne(c *comment) *thread { return &thread{root: c, comments: []*comment{c}} }

func TestSplitThreads(t *testing.T) {
	two := 2
	off := 99
	files := []*fileDiff{{
		Path:   "a.txt",
		Status: "modified",
		Hunks: []*hunk{{
			Header: "@@ -1,2 +1,2 @@",
			Lines: []diffLine{
				{"ctx", 1, 1, "one"},
				{"del", 2, 0, "two"},
				{"add", 0, 2, "TWO"},
			},
		}},
	}}
	inNew := threadOfOne(&comment{Path: "a.txt", Line: &two,
		placeSide: "new", placePath: "a.txt", placeLine: 2})
	inOld := threadOfOne(&comment{Path: "a.txt", Line: &two,
		placeSide: "old", placePath: "a.txt", placeLine: 2})
	// Unplaceable, but its file is in the diff -> goes above the file.
	fileLevel := threadOfOne(&comment{Path: "a.txt", Line: &off})
	// Its file is not in the diff at all -> global margin.
	orphan := threadOfOne(&comment{Path: "other.txt", Line: &two})

	inline, byFile, margin := splitThreads(files,
		[]*thread{inNew, inOld, fileLevel, orphan})

	if len(inline) != 2 || inline[0] != inNew || inline[1] != inOld {
		t.Errorf("inline = %d threads, want the two placeable ones", len(inline))
	}
	if len(byFile[0]) != 1 || byFile[0][0] != fileLevel {
		t.Errorf("file-level thread not routed above its file: %+v", byFile)
	}
	if len(margin) != 1 || margin[0] != orphan {
		t.Errorf("orphan thread not routed to margin: %d", len(margin))
	}
}

func TestBuildThreads(t *testing.T) {
	cs := []*comment{
		{ID: 1, Body: "root A"},
		{ID: 2, Body: "root B"},
		{ID: 3, InReplyTo: 1, Body: "reply to A"},
		{ID: 4, InReplyTo: 1, Body: "second reply to A"},
	}
	ts := buildThreads(cs)
	if len(ts) != 2 {
		t.Fatalf("got %d threads, want 2", len(ts))
	}
	if ts[0].root.ID != 1 || len(ts[0].comments) != 3 {
		t.Errorf("thread A should have root 1 and 3 comments: %+v", ts[0])
	}
	if ts[1].root.ID != 2 || len(ts[1].comments) != 1 {
		t.Errorf("thread B should have root 2 and 1 comment: %+v", ts[1])
	}
}
