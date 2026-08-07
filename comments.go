package main

import (
	"fmt"
	"sort"
	"strings"
)

type comment struct {
	ID        int64  `json:"id"`
	InReplyTo int64  `json:"in_reply_to_id"`
	Body      string `json:"body"`
	Path      string `json:"path"`
	Line      *int   `json:"line"`
	Side      string `json:"side"`
	CommitID  string `json:"commit_id"`
	CreatedAt string `json:"created_at"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`

	// Placement in the normalized diff, computed by classifyThreads.
	placeSide string // "new", "old", or "" (margin)
	placePath string
	placeLine int
	badge     *badge
}

// thread is a root review comment plus its replies, in chronological order.
// All placement decisions are made from the root.
type thread struct {
	root     *comment
	comments []*comment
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

// buildThreads groups review comments into threads. A reply carries
// in_reply_to_id pointing at the comment it answers; following that chain to a
// comment with no parent yields the thread root. Input order is chronological,
// so comments stay ordered within each thread and threads keep first-seen
// order.
func buildThreads(cs []*comment) []*thread {
	byID := map[int64]*comment{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	rootID := func(c *comment) int64 {
		id := c.ID
		seen := map[int64]bool{}
		for {
			cur, ok := byID[id]
			if !ok || cur.InReplyTo == 0 || seen[id] {
				return id
			}
			seen[id] = true
			id = cur.InReplyTo
		}
	}
	threadOf := map[int64]*thread{}
	var order []*thread
	for _, c := range cs {
		rid := rootID(c)
		t, ok := threadOf[rid]
		if !ok {
			t = &thread{}
			threadOf[rid] = t
			order = append(order, t)
		}
		t.comments = append(t.comments, c)
	}
	for _, t := range order {
		t.root = t.comments[0]
		for _, c := range t.comments {
			if c.InReplyTo == 0 {
				t.root = c
				break
			}
		}
	}
	return order
}

// classifyThreads decides where each thread's root belongs in the normalized
// diff, using three tiers tried in order:
//
//	new -- the commented line survives unchanged in headNow. Place it on the
//	       right side (context or added line).
//	old -- the line was changed or deleted during the review period, so it
//	       only exists on the left side. Map into the synthetic tree and place
//	       it on the deleted (red) row, flagged outdated.
//	""  -- unmappable; the caller sends it to a file box or the margin.
//
// Every mapping is exact. Nothing is interpolated, so a thread is dropped to a
// box rather than placed on a line it was not written about.
func classifyThreads(g *ghClient, repo string, pr int, headNow, synthetic, remote string) ([]*thread, error) {
	cs, err := fetchComments(g, repo, pr)
	if err != nil {
		return nil, err
	}
	threads := buildThreads(cs)

	staleSet := map[string]bool{}
	for _, t := range threads {
		r := t.root
		if r.Line != nil && r.Side == "RIGHT" && r.CommitID != "" && r.CommitID != headNow {
			staleSet[r.CommitID] = true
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
	for _, t := range threads {
		classifyOne(t.root, headNow, synthetic, cache)
	}
	return threads, nil
}

// classifyOne sets the placement fields on a single (root) comment.
func classifyOne(c *comment, headNow, synthetic string, cache map[lmKey]lmVal) {
	if c.Line == nil || c.Side != "RIGHT" || c.CommitID == "" || !haveObject(c.CommitID) {
		return
	}
	line := *c.Line
	if c.CommitID == headNow {
		c.placeSide, c.placePath, c.placeLine = "new", c.Path, line
		return
	}
	if p, n, ok := relocate(c.CommitID, headNow, c.Path, line, cache); ok {
		c.placeSide, c.placePath, c.placeLine = "new", p, n
		c.badge = &badge{"relocated", c.Path, line, c.CommitID}
		return
	}
	if p, n, ok := relocate(c.CommitID, synthetic, c.Path, line, cache); ok {
		c.placeSide, c.placePath, c.placeLine = "old", p, n
		c.badge = &badge{"outdated", c.Path, line, c.CommitID}
	}
}

type rowKey struct {
	path string
	line int
}

func rowSets(files []*fileDiff) (newRows, oldRows map[rowKey]bool) {
	newRows = map[rowKey]bool{}
	oldRows = map[rowKey]bool{}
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
	return
}

// rootKey is the (path,line) the thread's root anchors to in the diff.
func rootKey(t *thread) rowKey {
	r := t.root
	key := rowKey{r.placePath, r.placeLine}
	if key.path == "" {
		key.path = r.Path
	}
	if key.line == 0 && r.Line != nil {
		key.line = *r.Line
	}
	return key
}

// threadFile returns the index of the diff file a thread belongs to, or -1.
func threadFile(files []*fileDiff, t *thread) int {
	r := t.root
	cand := map[string]bool{r.Path: true}
	if r.placePath != "" {
		cand[r.placePath] = true
	}
	for i, f := range files {
		left := f.OldPath
		if left == "" {
			left = f.Path
		}
		if cand[f.Path] || cand[left] {
			return i
		}
	}
	return -1
}

// splitThreads routes each thread to one of three places: inline on a rendered
// diff row, a per-file box (its file is shown but its line is not), or the
// global margin (its file is not in this diff at all).
func splitThreads(files []*fileDiff, threads []*thread) (inline []*thread, byFile map[int][]*thread, margin []*thread) {
	newRows, oldRows := rowSets(files)
	byFile = map[int][]*thread{}
	for _, t := range threads {
		key := rootKey(t)
		switch {
		case t.root.placeSide == "new" && newRows[key]:
			inline = append(inline, t)
		case t.root.placeSide == "old" && oldRows[key]:
			inline = append(inline, t)
		default:
			if fi := threadFile(files, t); fi >= 0 {
				byFile[fi] = append(byFile[fi], t)
			} else {
				margin = append(margin, t)
			}
		}
	}
	return
}

// threadCounts returns, per file index, how many comments (across all threads
// anchored to that file) it carries. Margin threads match no file and are not
// counted.
func threadCounts(files []*fileDiff, threads []*thread) []int {
	counts := make([]int, len(files))
	for _, t := range threads {
		if fi := threadFile(files, t); fi >= 0 {
			counts[fi] += len(t.comments)
		}
	}
	return counts
}

func (c *comment) String() string {
	return fmt.Sprintf("%s:%v %s", c.Path, c.Line, c.User.Login)
}
