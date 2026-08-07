package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var defaultExcludes = []string{
	"*.lock", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock",
	"bun.lockb", "Cargo.lock", "Gemfile.lock", "poetry.lock", "go.sum",
	"*.snap", "*.generated.*", "*.pb.go", "*_pb2.py",
}

type viewContext struct {
	Repo       string
	PR         int
	Title      string
	HeadT      string
	HeadNow    string
	BaseT      string
	BaseNow    string
	Conflicts  []string
	DiffText   string
	Files      []*fileDiff
	Live       []*comment
	Margin     []*comment
	NewCommits string
}

func compute(opts *options, gh *ghClient) (*viewContext, error) {
	repo, err := resolveRepo(opts.repo)
	if err != nil {
		return nil, err
	}
	pr, err := fetchPR(gh, repo, opts.pr)
	if err != nil {
		return nil, err
	}
	headNow := pr.Head.SHA
	target := pr.Base.Ref

	headT := opts.since
	if headT == "" {
		headT, err = lastReviewedHead(gh, repo, opts.pr, opts.reviewer)
		if err != nil {
			return nil, err
		}
	}
	if headT == "" {
		return nil, fmt.Errorf("no submitted review by %s on %s#%d; pass --since <sha>",
			opts.reviewer, repo, opts.pr)
	}

	if err := fetchShas(opts.remote, opts.pr, []string{headT, headNow}); err != nil {
		return nil, err
	}
	gitRaw("fetch", "--quiet", opts.remote, target)
	tref := opts.remote + "/" + target
	if !haveObject(headT) {
		return nil, fmt.Errorf("%s unavailable; likely orphaned by a force-push. "+
			"Pass --since with a commit that still exists.", short(headT, 12))
	}

	baseT, err := mergeBase(headT, tref)
	if err != nil {
		return nil, err
	}
	baseNow, err := mergeBase(headNow, tref)
	if err != nil {
		return nil, err
	}
	tree, conflicts, err := normalize(headT, baseT, baseNow)
	if err != nil {
		return nil, err
	}

	excludes := append(append([]string{}, defaultExcludes...), opts.exclude...)
	var real []string
	for _, c := range conflicts {
		if !matches(c, excludes) {
			real = append(real, c)
		}
	}

	text, err := incrementalDiff(tree, headNow, append(excludes, real...))
	if err != nil {
		return nil, err
	}
	// Conflicted files cannot be normalized; show them against the full PR
	// diff instead.
	for _, c := range real {
		d, err := git("diff", "--find-renames", baseNow, headNow, "--", c)
		if err != nil {
			return nil, err
		}
		text += d
	}

	files := parseDiff(text)
	classified, err := classifyComments(gh, repo, opts.pr, headNow, tree, opts.remote)
	if err != nil {
		return nil, err
	}
	live, margin := splitPlaceable(files, classified)

	nc, err := git("rev-list", "--count", baseT+".."+baseNow)
	if err != nil {
		return nil, err
	}

	return &viewContext{
		Repo: repo, PR: opts.pr, Title: pr.Title,
		HeadT: headT, HeadNow: headNow,
		BaseT: baseT, BaseNow: baseNow,
		Conflicts: real, DiffText: text, Files: files,
		Live: live, Margin: margin,
		NewCommits: strings.TrimSpace(nc),
	}, nil
}

func matches(path string, patterns []string) bool {
	base := filepath.Base(path)
	for _, p := range patterns {
		re := fnmatchRegexp(p)
		if re.MatchString(path) || re.MatchString(base) {
			return true
		}
	}
	return false
}

// fnmatchRegexp translates a shell glob to a regexp with fnmatch semantics:
// '*' matches any run of characters including '/'.
func fnmatchRegexp(pat string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString(`(?s)^`)
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch c {
		case '*':
			b.WriteString(`.*`)
		case '?':
			b.WriteString(`.`)
		case '[':
			j := i + 1
			if j < len(pat) && (pat[j] == '!' || pat[j] == '^') {
				j++
			}
			if j < len(pat) && pat[j] == ']' {
				j++
			}
			for j < len(pat) && pat[j] != ']' {
				j++
			}
			if j >= len(pat) {
				b.WriteString(regexp.QuoteMeta("["))
			} else {
				inner := strings.ReplaceAll(pat[i+1:j], `\`, `\\`)
				if strings.HasPrefix(inner, "!") {
					inner = "^" + inner[1:]
				}
				b.WriteString("[" + inner + "]")
				i = j
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString(`$`)
	return regexp.MustCompile(b.String())
}
