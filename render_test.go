package main

import (
	"strings"
	"testing"
	"time"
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

func TestThreadRowBadgeLink(t *testing.T) {
	c := &comment{
		placeSide: "old", placeLine: 10,
		badge: &badge{kind: "outdated", origPath: "a.go", origLine: 10,
			commitID: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"},
	}
	c.User.Login = "octocat"
	row := threadRow(&thread{root: c, comments: []*comment{c}}, "github.com", "acme/widgets")
	if !strings.Contains(row, `href="https://github.com/acme/widgets/commit/eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"`) {
		t.Errorf("badge commit should link:\n%s", row)
	}
	if !strings.Contains(row, ">eeeeeee</a>") {
		t.Errorf("badge link text should be the short sha:\n%s", row)
	}
	if !strings.Contains(row, "cthread out") {
		t.Errorf("outdated thread row should carry the out class:\n%s", row)
	}
	if !strings.Contains(row, "Comment on line L10") {
		t.Errorf("inline thread should show the GitHub-style line ref:\n%s", row)
	}
}

func TestRenderPicker(t *testing.T) {
	ctx := &viewContext{
		Repo: "o/r", Host: "github.com", PR: 1, Title: "t",
		HeadT:   "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		HeadNow: "cccccccccccccccccccccccccccccccccccccccc",
		Versions: []version{
			{SHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Available: true},
			{SHA: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Available: true, Label: labelLastReview},
			{SHA: "cccccccccccccccccccccccccccccccccccccccc", Available: true, Label: labelLatest},
			{SHA: "dddddddddddddddddddddddddddddddddddddddd", Available: false},
		},
	}
	html := renderPage(ctx, "tok")
	// The current base (HeadT) and target (HeadNow) radios are checked.
	if !strings.Contains(html, `value="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" checked`) {
		t.Error("base radio for HeadT should be checked")
	}
	if !strings.Contains(html, `name=vtarget value="cccccccccccccccccccccccccccccccccccccccc" checked`) {
		t.Error("target radio for HeadNow should be checked")
	}
	// An unavailable version is disabled and marked.
	if !strings.Contains(html, "unavail") || !strings.Contains(html, "disabled") {
		t.Error("unavailable version should be disabled")
	}
	// Markers render, with the review marker as a distinct blue pill.
	if !strings.Contains(html, `class='vmark review'>Your last review`) {
		t.Error("the last-review marker should render as a review pill")
	}
	if !strings.Contains(html, `class='vmark'>Latest`) {
		t.Error("the latest marker should render as a neutral pill")
	}
	// The button labels the selection by version number (v2 = HeadT, v3 = HeadNow).
	if !strings.Contains(html, "v2 &rarr; v3") {
		t.Errorf("button should show selected version numbers:\n%s", "button label missing")
	}
	// A selectable Base row (full PR) is present.
	if !strings.Contains(html, `name=vbase value="base"`) {
		t.Error("a selectable Base row should be present")
	}

	// When FullBase is set, the button reads "Base" and the Base radio checks.
	ctx.FullBase = true
	fb := renderPage(ctx, "tok")
	if !strings.Contains(fb, "Base &rarr; v3") {
		t.Errorf("full-base button should read 'Base -> v3':\n%s", "full-base button label missing")
	}
	if !strings.Contains(fb, `name=vbase value="base" checked`) {
		t.Error("Base radio should be checked in full-base view")
	}
	// No picker element when there are no versions (the CSS class always
	// appears in the stylesheet, so check for the element).
	if strings.Contains(renderPage(&viewContext{Repo: "o/r", PR: 1}, "tok"), "class=vpick") {
		t.Error("picker should be absent when there are no versions")
	}
	if !strings.Contains(html, "class=vpick") {
		t.Error("picker element should be present when versions exist")
	}
}

func TestRenderLoadingAndError(t *testing.T) {
	load := renderLoading("o/r", 7, "Fix the bug")
	if !strings.Contains(load, "<title>Fix the bug · o/r#7</title>") {
		t.Errorf("loading page title wrong:\n%s", load)
	}
	if !strings.Contains(load, "loading the diff") || !strings.Contains(load, "class=spin") {
		t.Error("loading page should show a spinner and loading text")
	}
	if !strings.Contains(load, "location.reload()") {
		t.Error("loading page should reload itself until ready")
	}

	e := renderError("o/r", 7, "Fix the bug", "boom")
	if !strings.Contains(e, "Could not build the diff") || !strings.Contains(e, "boom") {
		t.Errorf("error page should show the failure:\n%s", e)
	}
	if strings.Contains(e, "location.reload()") {
		t.Error("error page should not reload")
	}
}

func TestRenderIncludesSpinner(t *testing.T) {
	html := renderPage(&viewContext{Repo: "o/r", PR: 1}, "tok")
	if !strings.Contains(html, `id=spinner`) || !strings.Contains(html, "class=spin>") {
		t.Error("the loading spinner element should be present")
	}
	if !strings.Contains(html, "sp.style.display='flex'") {
		t.Error("version selection should reveal the spinner")
	}
}

func TestHumanizeTime(t *testing.T) {
	if humanizeTime("") != "" || humanizeTime("not-a-date") != "" {
		t.Error("empty/invalid input should yield empty string")
	}
	now := time.Now()
	cases := map[string]string{
		now.Add(-30 * time.Second).Format(time.RFC3339):   "just now",
		now.Add(-5 * time.Minute).Format(time.RFC3339):    "5m ago",
		now.Add(-3 * time.Hour).Format(time.RFC3339):      "3h ago",
		now.Add(-2 * 24 * time.Hour).Format(time.RFC3339): "2d ago",
	}
	for in, want := range cases {
		if got := humanizeTime(in); got != want {
			t.Errorf("humanizeTime(%q) = %q, want %q", in, got, want)
		}
	}
	// Old timestamps fall back to an absolute date.
	old := "2020-01-15T10:00:00Z"
	if got := humanizeTime(old); got != "Jan 15, 2020" {
		t.Errorf("old date = %q, want Jan 15, 2020", got)
	}
}

func TestThreadBoxAboveFile(t *testing.T) {
	line := 28
	root := &comment{Path: "x.ts", Line: &line, Body: "why re-export?"}
	root.User.Login = "will"
	reply := &comment{Path: "x.ts", InReplyTo: 1, Body: "leftover artifact"}
	reply.User.Login = "byron"
	box := threadBox(&thread{root: root, comments: []*comment{root, reply}},
		"github.com", "o/r", true)
	if !strings.Contains(box, "Thread on line 28") {
		t.Errorf("box should name the line:\n%s", box)
	}
	if !strings.Contains(box, "why re-export?") || !strings.Contains(box, "leftover artifact") {
		t.Errorf("box should include every comment in the thread:\n%s", box)
	}
	if !strings.Contains(box, "will") || !strings.Contains(box, "byron") {
		t.Errorf("box should include both authors:\n%s", box)
	}
	if !strings.Contains(box, "<code>x.ts</code>") {
		t.Errorf("box with showPath should include the file path:\n%s", box)
	}
}
