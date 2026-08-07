package main

import (
	"strings"
	"testing"
)

func renderTreeHTML(files []*fileDiff, counts []int) string {
	var b strings.Builder
	renderTree(&b, buildFileTree(files, counts), 0)
	return b.String()
}

func TestTreeCompressesSingleChildDirs(t *testing.T) {
	files := []*fileDiff{
		{Path: "server/www/migrations/general/0910.sql", Status: "added"},
		{Path: "src/a.ts", Status: "modified"},
		{Path: "src/b.ts", Status: "deleted"},
	}
	html := renderTreeHTML(files, make([]int, len(files)))

	// The single-child chain collapses into one folder node.
	if !strings.Contains(html, ">server/www/migrations/general</span>") {
		t.Errorf("single-child chain should compress:\n%s", html)
	}
	// A directory with two children stays as its own node.
	if !strings.Contains(html, ">src</span>") {
		t.Errorf("multi-child dir should not compress:\n%s", html)
	}
	// Leaf names are the basenames, not full paths.
	if !strings.Contains(html, ">a.ts</span>") || !strings.Contains(html, ">0910.sql</span>") {
		t.Errorf("leaves should show basenames:\n%s", html)
	}
}

func TestTreeFileLinksAndStatus(t *testing.T) {
	files := []*fileDiff{
		{Path: "src/App.tsx", Status: "added"},
		{Path: "src/old.go", Status: "modified"},
	}
	html := renderTreeHTML(files, []int{0, 0})

	if !strings.Contains(html, `href="#f0"`) || !strings.Contains(html, `href="#f1"`) {
		t.Errorf("files should link to their diff anchors:\n%s", html)
	}
	if !strings.Contains(html, `data-path="src/app.tsx"`) {
		t.Errorf("data-path should be the lowercased full path:\n%s", html)
	}
	if !strings.Contains(html, "si-add") || !strings.Contains(html, "si-mod") {
		t.Errorf("status icons should reflect the change kind:\n%s", html)
	}
}

func TestTreeCommentBadge(t *testing.T) {
	files := []*fileDiff{{Path: "a.go", Status: "modified"}}
	html := renderTreeHTML(files, []int{3})
	if !strings.Contains(html, "cbadge") || !strings.Contains(html, ">3</span>") {
		t.Errorf("a file with comments should show a badge:\n%s", html)
	}

	html = renderTreeHTML(files, []int{0})
	if strings.Contains(html, "cbadge") {
		t.Errorf("a file with no comments should have no badge:\n%s", html)
	}
}

func TestThreadCounts(t *testing.T) {
	files := []*fileDiff{
		{Path: "a.go"},
		{Path: "b.go", OldPath: "b_old.go"},
	}
	th := func(path string, n int) *thread {
		cs := make([]*comment, n)
		for i := range cs {
			cs[i] = &comment{Path: path}
		}
		return &thread{root: cs[0], comments: cs}
	}
	// A thread on a.go with 2 comments, a single-comment thread whose root
	// path is b's old name, and a thread on a file not in the diff.
	threads := []*thread{th("a.go", 2), th("b_old.go", 1), th("gone.go", 5)}
	counts := threadCounts(files, threads)
	if counts[0] != 2 {
		t.Errorf("a.go count = %d, want 2", counts[0])
	}
	if counts[1] != 1 {
		t.Errorf("b.go count = %d, want 1 (matched via old path)", counts[1])
	}
}
