package main

import (
	"regexp"
	"strings"
)

// diffLine is one line of a hunk. Old and New are 1-based line numbers;
// 0 means the line does not exist on that side.
type diffLine struct {
	Kind string // "ctx", "add", "del"
	Old  int
	New  int
	Text string
}

type hunk struct {
	Header string
	Lines  []diffLine
}

type fileDiff struct {
	Path    string
	OldPath string
	Status  string // "modified", "added", "deleted", "renamed"
	Binary  bool
	Hunks   []*hunk
}

var (
	hunkRE    = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$`)
	diffGitRE = regexp.MustCompile(`^diff --git a/(.*) b/(.*)$`)
)

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// parseDiff parses a unified diff into files, hunks and numbered lines.
func parseDiff(text string) []*fileDiff {
	var files []*fileDiff
	var cur *fileDiff
	var h *hunk
	oldNo, newNo := 0, 0

	lines := strings.Split(text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	for _, ln := range lines {
		if strings.HasPrefix(ln, "diff --git ") {
			cur = &fileDiff{Status: "modified"}
			files = append(files, cur)
			h = nil
			if m := diffGitRE.FindStringSubmatch(ln); m != nil {
				cur.OldPath, cur.Path = m[1], m[2]
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(ln, "new file mode"):
			cur.Status = "added"
		case strings.HasPrefix(ln, "deleted file mode"):
			cur.Status = "deleted"
		case strings.HasPrefix(ln, "rename from "):
			cur.OldPath = ln[len("rename from "):]
			cur.Status = "renamed"
		case strings.HasPrefix(ln, "rename to "):
			cur.Path = ln[len("rename to "):]
			cur.Status = "renamed"
		case strings.HasPrefix(ln, "Binary files"):
			cur.Binary = true
		case strings.HasPrefix(ln, "--- "):
		case strings.HasPrefix(ln, "+++ "):
			if ln[4:] != "/dev/null" {
				if strings.HasPrefix(ln, "+++ b/") {
					cur.Path = ln[6:]
				} else {
					cur.Path = ln[4:]
				}
			}
		case strings.HasPrefix(ln, "@@"):
			m := hunkRE.FindStringSubmatch(ln)
			if m == nil {
				continue
			}
			oldNo, newNo = atoi(m[1]), atoi(m[3])
			h = &hunk{Header: ln}
			cur.Hunks = append(cur.Hunks, h)
		default:
			if h == nil {
				continue
			}
			switch {
			case strings.HasPrefix(ln, "+"):
				h.Lines = append(h.Lines, diffLine{"add", 0, newNo, ln[1:]})
				newNo++
			case strings.HasPrefix(ln, "-"):
				h.Lines = append(h.Lines, diffLine{"del", oldNo, 0, ln[1:]})
				oldNo++
			case strings.HasPrefix(ln, `\`):
			default:
				var txt string
				if len(ln) > 0 {
					txt = ln[1:]
				}
				h.Lines = append(h.Lines, diffLine{"ctx", oldNo, newNo, txt})
				oldNo++
				newNo++
			}
		}
	}

	out := files[:0]
	for _, f := range files {
		if f.Path != "" {
			out = append(out, f)
		}
	}
	return out
}
