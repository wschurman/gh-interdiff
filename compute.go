package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cli/go-gh/v2/pkg/auth"
)

var defaultExcludes = []string{
	"*.lock", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock",
	"bun.lockb", "Cargo.lock", "Gemfile.lock", "poetry.lock", "go.sum",
	"*.snap", "*.generated.*", "*.pb.go", "*_pb2.py",
}

// fullBaseRef is the sentinel base selection meaning "the target branch base",
// which yields the full PR diff rather than an incremental one.
const fullBaseRef = "base"

// resolveBase decides the left side of the diff. Precedence: an explicit
// --base (SHA or the "base" sentinel) wins; otherwise the last review anchors
// the diff when one exists; otherwise the whole PR. --since-last-review only
// changes the no-review case from "whole PR" into an error, which the
// lastReview callback reports.
func resolveBase(base string, lastReview func() (string, error)) (headT string, fullBase, fromReview bool, err error) {
	switch {
	case base == fullBaseRef:
		return "", true, false, nil
	case base != "":
		if !validSHA(base) {
			return "", false, false, fmt.Errorf("invalid base SHA %q", base)
		}
		return base, false, false, nil
	}
	rev, err := lastReview()
	if err != nil {
		return "", false, false, err
	}
	if rev == "" {
		return "", true, false, nil // no review: the whole PR
	}
	if !validSHA(rev) {
		return "", false, false, fmt.Errorf("invalid review-time SHA %q", rev)
	}
	return rev, false, true, nil
}

type viewContext struct {
	Repo           string
	Host           string
	PR             int
	Title          string
	HeadT          string
	HeadNow        string
	BaseT          string
	BaseNow        string
	Conflicts      []string
	DiffText       string
	Files          []*fileDiff
	InlineThreads  []*thread
	FileThreads    map[int][]*thread
	MarginThreads  []*thread
	Counts         []int
	NewCommits     string
	Versions       []version // for the browser view's version picker
	FullBase       bool      // base side is the target branch base (full PR)
	BaseFromReview bool      // base side came from the reviewer's last review
}

func compute(opts *options, gh *ghClient) (*viewContext, error) {
	repo, err := resolveRepo(opts.repo)
	if err != nil {
		return nil, err
	}
	remote := resolveRemote(opts.remote, repo)
	dbg("compute: repo=%s remote=%s base=%q target=%q review=%v",
		repo, remote, opts.base, opts.target, opts.sinceLastReview)
	pr, err := fetchPR(gh, repo, opts.pr)
	if err != nil {
		return nil, err
	}

	// --base and --target accept "vN" version labels in addition to SHAs;
	// resolve those against the version list (one lookup covers both).
	baseArg, targetArg := opts.base, opts.target
	if isVersionRef(baseArg) || isVersionRef(targetArg) {
		vs, err := listVersions(gh, repo, opts.pr, remote, opts.reviewer)
		if err != nil {
			return nil, err
		}
		if isVersionRef(baseArg) {
			if baseArg, err = resolveVersionRef(vs, baseArg); err != nil {
				return nil, err
			}
		}
		if isVersionRef(targetArg) {
			if targetArg, err = resolveVersionRef(vs, targetArg); err != nil {
				return nil, err
			}
		}
	}

	headNow := pr.Head.SHA
	if targetArg != "" {
		headNow = targetArg // an explicitly chosen target version
	}
	target := pr.Base.Ref
	if !validSHA(headNow) {
		return nil, fmt.Errorf("invalid target SHA %q", headNow)
	}

	// Resolve the base (left) side. A full-base left side is derived below
	// once base_now is known.
	headT, fullBase, fromReview, err := resolveBase(baseArg,
		func() (string, error) {
			rev, err := lastReviewedHead(gh, repo, opts.pr, opts.reviewer)
			if err != nil {
				return "", err
			}
			if rev == "" && opts.sinceLastReview {
				return "", fmt.Errorf("no submitted review by %s on %s#%d",
					opts.reviewer, repo, opts.pr)
			}
			return rev, nil
		})
	if err != nil {
		return nil, err
	}

	toFetch := []string{headNow}
	if !fullBase {
		toFetch = append(toFetch, headT)
	}
	if err := fetchShas(remote, opts.pr, toFetch); err != nil {
		return nil, err
	}
	// --end-of-options guards against a base ref name that begins with "-".
	gitRaw("fetch", "--quiet", remote, "--end-of-options", target)
	tref := remote + "/" + target
	if !haveObject(tref) {
		return nil, fmt.Errorf("could not resolve %s; fetching %q from %q failed",
			tref, target, remote)
	}
	if !fullBase && !haveObject(headT) {
		return nil, fmt.Errorf("%s unavailable; likely orphaned by a force-push. "+
			"Pass --base with a commit that still exists.", short(headT, 12))
	}

	baseNow, err := mergeBase(headNow, tref)
	if err != nil {
		return nil, err
	}
	if fullBase {
		// Diff from the target branch base: normalizing base_now onto itself is
		// a no-op, so the final diff is base_now..head_now — the whole PR.
		headT = baseNow
	}
	baseT, err := mergeBase(headT, tref)
	if err != nil {
		return nil, err
	}
	dbg("heads: base=%s target=%s | branch base %s -> %s | fullBase=%v",
		short(headT, 12), short(headNow, 12), short(baseT, 12), short(baseNow, 12), fullBase)
	tree, conflicts, err := normalize(headT, baseT, baseNow)
	if err != nil {
		return nil, err
	}
	if len(conflicts) > 0 {
		dbg("normalize: %d conflicted path(s): %s", len(conflicts), strings.Join(conflicts, ", "))
	}

	excludes := append(append([]string{}, defaultExcludes...), opts.exclude...)
	var real []string
	for _, c := range conflicts {
		if !matches(c, excludes) {
			real = append(real, c)
		}
	}

	// real holds attacker-controlled file paths, so it goes through the
	// literal-pathspec channel.
	text, err := incrementalDiff(tree, headNow, excludes, real)
	if err != nil {
		return nil, err
	}
	// Conflicted files cannot be normalized; show them against the full PR
	// diff instead.
	for _, c := range real {
		d, err := git("diff", "--find-renames", baseNow, headNow, "--", ":(literal)"+c)
		if err != nil {
			return nil, err
		}
		text += d
	}

	files := parseDiff(text)
	threads, err := classifyThreads(gh, repo, opts.pr, headNow, tree, remote)
	if err != nil {
		return nil, err
	}
	inline, byFile, margin := splitThreads(files, threads)
	counts := threadCounts(files, threads)
	dbg("result: %d file(s), %d thread(s) (%d inline, %d margin)",
		len(files), len(threads), len(inline), len(margin))

	nc, err := git("rev-list", "--count", baseT+".."+baseNow)
	if err != nil {
		return nil, err
	}

	host, _ := auth.DefaultHost()
	return &viewContext{
		Repo: repo, Host: host, PR: opts.pr, Title: pr.Title,
		HeadT: headT, HeadNow: headNow,
		BaseT: baseT, BaseNow: baseNow,
		Conflicts: real, DiffText: text, Files: files,
		InlineThreads: inline, FileThreads: byFile, MarginThreads: margin,
		Counts:         counts,
		NewCommits:     strings.TrimSpace(nc),
		FullBase:       fullBase,
		BaseFromReview: fromReview,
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
