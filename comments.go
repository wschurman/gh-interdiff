package main

import (
	"fmt"
	"sort"
	"strings"
)

type comment struct {
	Body     string `json:"body"`
	Path     string `json:"path"`
	Line     *int   `json:"line"`
	Side     string `json:"side"`
	CommitID string `json:"commit_id"`
	User     struct {
		Login string `json:"login"`
	} `json:"user"`

	// Placement in the normalized diff, computed by classifyComments.
	placeSide string // "new", "old", or "" (margin)
	placePath string
	placeLine int
	badge     *badge
}

type badge struct {
	kind     string // "relocated" or "outdated"
	origPath string
	origLine int
	commitID string
}

type lmKey struct{ from, to, path string }

type lmVal struct {
	target   string
	m        map[int]int
	identity bool // file is byte-identical between the two commits
}

// lineMap builds the complete {old_line: new_line} map for path between two
// commits.
//
// It uses -U<huge> so the whole file is one hunk and every surviving line is
// an explicit context line. That makes the mapping exhaustive and removes the
// need for any hunk-offset arithmetic, which is where off-by-one bugs live.
func lineMap(cFrom, cTo, path string, cache map[lmKey]lmVal) lmVal {
	key := lmKey{cFrom, cTo, path}
	if v, ok := cache[key]; ok {
		return v
	}

	target := path
	ns, _, _ := gitRaw("diff", "--name-status", "--find-renames", cFrom, cTo)
	for _, ln := range strings.Split(ns, "\n") {
		p := strings.Split(ln, "\t")
		if len(p) >= 3 && strings.HasPrefix(p[0], "R") && p[1] == path {
			target = p[2]
			break
		}
	}

	txt, _, _ := gitRaw("diff", "--find-renames", "-U1000000", cFrom, cTo,
		"--", path, target)
	if strings.TrimSpace(txt) == "" {
		v := lmVal{target: target, identity: true}
		cache[key] = v
		return v
	}

	var f *fileDiff
	for _, x := range parseDiff(txt) {
		if x.Path == target || x.OldPath == path {
			f = x
			break
		}
	}
	if f == nil || f.Binary || f.Status == "deleted" {
		v := lmVal{target: target, m: map[int]int{}}
		cache[key] = v
		return v
	}

	m := map[int]int{}
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.Kind == "ctx" && l.Old != 0 && l.New != 0 {
				m[l.Old] = l.New
			}
		}
	}
	v := lmVal{target: target, m: m}
	cache[key] = v
	return v
}

// relocate maps (path, line) at cFrom to (path, line) at cTo.
// ok is false when the line does not survive.
func relocate(cFrom, cTo, path string, line int, cache map[lmKey]lmVal) (string, int, bool) {
	v := lineMap(cFrom, cTo, path, cache)
	if v.identity {
		return v.target, line, true
	}
	if n, ok := v.m[line]; ok {
		return v.target, n, true
	}
	return "", 0, false
}

// classifyComments decides where each review comment belongs in the
// normalized diff.
//
// Three tiers, tried in order:
//
//	new -- the commented line survives unchanged in headNow. Place it on the
//	       right side (context or added line).
//	old -- the line was changed or deleted during the review period, so it
//	       only exists on the left side. Map into the synthetic tree and place
//	       it on the deleted (red) row, flagged outdated.
//	""  -- unmappable; the caller sends it to the margin.
//
// Every mapping is exact. Nothing is interpolated, so a comment is dropped to
// the margin rather than placed on a line it was not written about.
func classifyComments(g *ghClient, repo string, pr int, headNow, synthetic, remote string) ([]*comment, error) {
	cs, err := fetchComments(g, repo, pr)
	if err != nil {
		return nil, err
	}

	staleSet := map[string]bool{}
	for _, c := range cs {
		if c.Line != nil && c.Side == "RIGHT" && c.CommitID != "" && c.CommitID != headNow {
			staleSet[c.CommitID] = true
		}
	}
	if len(staleSet) > 0 {
		stale := make([]string, 0, len(staleSet))
		for s := range staleSet {
			stale = append(stale, s)
		}
		sort.Strings(stale)
		if err := fetchShas(remote, pr, stale); err != nil {
			return nil, err
		}
	}

	cache := map[lmKey]lmVal{}
	for _, c := range cs {
		if c.Line == nil || c.Side != "RIGHT" || c.CommitID == "" || !haveObject(c.CommitID) {
			continue
		}
		line := *c.Line
		if c.CommitID == headNow {
			c.placeSide, c.placePath, c.placeLine = "new", c.Path, line
			continue
		}
		if p, n, ok := relocate(c.CommitID, headNow, c.Path, line, cache); ok {
			c.placeSide, c.placePath, c.placeLine = "new", p, n
			c.badge = &badge{"relocated", c.Path, line, c.CommitID}
			continue
		}
		if p, n, ok := relocate(c.CommitID, synthetic, c.Path, line, cache); ok {
			c.placeSide, c.placePath, c.placeLine = "old", p, n
			c.badge = &badge{"outdated", c.Path, line, c.CommitID}
			continue
		}
	}
	return cs, nil
}

type rowKey struct {
	path string
	line int
}

// splitPlaceable keeps a placement only if the row it names is actually
// rendered.
//
// Without this check a comment whose anchor line falls outside every hunk is
// silently dropped: it never matches a rendered row and never reaches the
// margin either.
func splitPlaceable(files []*fileDiff, classified []*comment) (live, margin []*comment) {
	newRows := map[rowKey]bool{}
	oldRows := map[rowKey]bool{}
	for _, f := range files {
		left := f.OldPath
		if left == "" {
			left = f.Path
		}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.New != 0 {
					newRows[rowKey{f.Path, l.New}] = true
				}
				if l.Kind == "del" && l.Old != 0 {
					oldRows[rowKey{left, l.Old}] = true
				}
			}
		}
	}

	for _, c := range classified {
		key := rowKey{c.placePath, c.placeLine}
		if key.path == "" {
			key.path = c.Path
		}
		if key.line == 0 && c.Line != nil {
			key.line = *c.Line
		}
		switch {
		case c.placeSide == "new" && newRows[key]:
			live = append(live, c)
		case c.placeSide == "old" && oldRows[key]:
			live = append(live, c)
		default:
			margin = append(margin, c)
		}
	}
	return live, margin
}

func (c *comment) String() string {
	return fmt.Sprintf("%s:%v %s", c.Path, c.Line, c.User.Login)
}
