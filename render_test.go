package main

import (
	"strings"
	"testing"
)

func TestRenderLinks(t *testing.T) {
	ctx := &viewContext{
		Repo:    "acme/widgets",
		Host:    "github.com",
		PR:      42,
		Title:   "Add the frobnicator",
		HeadT:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		HeadNow: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		BaseT:   "cccccccccccccccccccccccccccccccccccccccc",
		BaseNow: "dddddddddddddddddddddddddddddddddddddddd",
	}
	html := renderPage(ctx, "tok")

	prLink := `href="https://github.com/acme/widgets/pull/42"`
	if strings.Count(html, prLink) != 2 {
		t.Errorf("expected the PR link twice (title + meta), got %d", strings.Count(html, prLink))
	}
	if !strings.Contains(html, ">Add the frobnicator</a>") {
		t.Error("title should be a link")
	}
	for _, sha := range []string{"aaaaaaaa", "bbbbbbbb", "cccccccc", "dddddddd"} {
		want := `href="https://github.com/acme/widgets/commit/` + strings.Repeat(sha[:1], 40) + `"`
		if !strings.Contains(html, want) {
			t.Errorf("missing commit link for %s", sha)
		}
	}
}

func TestRenderHighlightsCode(t *testing.T) {
	ctx := &viewContext{
		Repo: "o/r", Host: "github.com", PR: 1, Title: "t",
		Files: []*fileDiff{{
			Path:   "main.go",
			Status: "modified",
			Hunks: []*hunk{{
				Header: "@@ -1,2 +1,2 @@",
				Lines: []diffLine{
					{"ctx", 1, 1, "package main"},
					{"del", 2, 0, "var x = 1"},
					{"add", 0, 2, "var y = 2"},
				},
			}},
		}},
	}
	html := renderPage(ctx, "tok")
	// The added line sits in an "add" row and its keyword is colored.
	if !strings.Contains(html, `<span class=hl-k>var</span> y = <span class=hl-n>2</span>`) {
		t.Errorf("added line not highlighted as expected:\n%s", html)
	}
	// The deleted line keeps its own old value on the del side.
	if !strings.Contains(html, `<span class=hl-k>var</span> x = <span class=hl-n>1</span>`) {
		t.Errorf("deleted line not highlighted as expected:\n%s", html)
	}
}

func TestCommentRowBadgeLink(t *testing.T) {
	c := &comment{
		badge: &badge{kind: "outdated", origPath: "a.go", origLine: 10,
			commitID: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"},
	}
	c.User.Login = "octocat"
	row := commentRow(c, "github.com", "acme/widgets")
	if !strings.Contains(row, `href="https://github.com/acme/widgets/commit/eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"`) {
		t.Errorf("badge commit should link:\n%s", row)
	}
	if !strings.Contains(row, ">eeeeeee</a>") {
		t.Errorf("badge link text should be the short sha:\n%s", row)
	}
}
