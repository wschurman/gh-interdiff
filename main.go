// Command gh-interdiff reviews a GitHub PR by diffing any two of its versions,
// without base-branch churn.
//
//	base_T      = merge-base(head_T, target)
//	base_now    = merge-base(head_now, target)
//	synthetic_T = merge-tree(--merge-base=base_T, base_now, head_T)
//	review_diff = diff(synthetic_T, head_now)
//
// synthetic_T replays the PR's *content* at review time onto the current base
// as a single 3-way merge, so both sides of the final diff sit on the same
// base and base churn cancels out. Workflow-agnostic: merge commits, rebases,
// amends and squashes all rewrite the commit graph but none of them change
// the tree.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	gh "github.com/cli/go-gh/v2"
)

const usageText = `gh interdiff -- review a GitHub PR by diffing any two of its versions,
without base-branch churn.

Usage:
  gh interdiff [<pr>] [flags]

When <pr> is omitted, it is inferred from the current branch.

Flags:
  --non-interactive   print the incremental diff to stdout instead of serving
  --list-versions     list the PR's version history (heads over time) and exit
  --repo owner/name   repository (default: repo of the current directory; requires <pr>)
  --remote name       git remote to fetch from (default: the remote matching the repo)
  --base SHA|vN        base version to diff from: a head SHA, a "vN" label, or
                       "base" for the PR base (the whole PR)
  --since-last-review  error instead of showing the whole PR when you have no
                       submitted review
  --target SHA|vN      target version to diff to: a head SHA or a "vN" label (default: the current head)
  --reviewer LOGIN     whose reviews anchor the diff (default: @me)
  --exclude GLOB       extra path glob to exclude (repeatable)
  --port N             port to listen on (default: random)
  --no-open            do not open a browser
  --debug              log diagnostics (git commands, API calls, timings) to stderr

By default the diff starts at your last submitted review when you have one,
and covers the whole PR otherwise. --base and --target select any two versions
from --list-versions. Every diff cancels base-branch churn.

Requires: git >= 2.38, gh CLI (authenticated).
`

type options struct {
	repo            string
	remote          string
	base            string
	sinceLastReview bool
	target          string
	reviewer        string
	exclude         []string
	pr              int
	port            int
	noOpen          bool
	debug           bool
}

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "interdiff: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			fmt.Print(usageText)
			return nil
		}
	}
	return runReview(args)
}

func runReview(args []string) error {
	opts := &options{}
	fs := flag.NewFlagSet("interdiff", flag.ContinueOnError)
	fs.Usage = func() { fmt.Print(usageText) }
	var excl stringList
	var nonInteractive, listVers bool
	fs.BoolVar(&nonInteractive, "non-interactive", false, "print the diff to stdout")
	fs.BoolVar(&listVers, "list-versions", false, "list the PR's version history and exit")
	fs.StringVar(&opts.repo, "repo", "", "repository as owner/name")
	fs.StringVar(&opts.remote, "remote", "", "git remote to fetch from (default: auto-detect)")
	fs.StringVar(&opts.base, "base", "", "base version head SHA")
	fs.BoolVar(&opts.sinceLastReview, "since-last-review", false, "error instead of showing the whole PR when you have no review")
	fs.StringVar(&opts.target, "target", "", "target version head SHA")
	fs.StringVar(&opts.reviewer, "reviewer", "@me", "whose review --since-last-review uses")
	fs.Var(&excl, "exclude", "extra path glob to exclude (repeatable)")
	fs.IntVar(&opts.port, "port", 0, "port to listen on")
	fs.BoolVar(&opts.noOpen, "no-open", false, "do not open a browser")
	fs.BoolVar(&opts.debug, "debug", false, "log diagnostics to stderr")

	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}
	opts.exclude = excl
	debugEnabled = opts.debug
	if err := resolvePRNumber(opts, pos); err != nil {
		return err
	}

	ghc, err := newGHClient()
	if err != nil {
		return err
	}
	switch {
	case listVers:
		return cmdListVersions(opts, ghc)
	case nonInteractive:
		return cmdDiff(opts, ghc)
	default:
		return cmdServe(opts, ghc)
	}
}

// resolvePRNumber takes the PR number from the positional arguments, or
// infers it from the current branch when none is given.
func resolvePRNumber(opts *options, pos []string) error {
	switch len(pos) {
	case 0:
		pr, err := inferPR(opts.repo)
		if err != nil {
			return err
		}
		opts.pr = pr
		return nil
	case 1:
		pr, err := strconv.Atoi(pos[0])
		if err != nil {
			return fmt.Errorf("invalid PR number %q", pos[0])
		}
		opts.pr = pr
		return nil
	default:
		return fmt.Errorf("expected at most one <pr> argument, got %d", len(pos))
	}
}

// inferPR resolves the PR for the current branch via `gh pr view`, which
// already knows how to map a branch to its PR (fork remotes included).
func inferPR(repo string) (int, error) {
	if repo != "" {
		return 0, fmt.Errorf("cannot infer the PR number when --repo is set; " +
			"pass a PR number")
	}
	stdout, stderr, err := gh.Exec("pr", "view", "--json", "number")
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return 0, fmt.Errorf("no PR number given and none found for the "+
			"current branch:\n%s", msg)
	}
	var out struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.Number == 0 {
		return 0, fmt.Errorf("could not parse the PR number from `gh pr view`")
	}
	return out.Number, nil
}

// parseInterleaved parses flags that may appear before or after positional
// arguments, which the flag package does not support on its own. A "--"
// terminator is honored: everything after it is positional, even if it looks
// like a flag.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for len(args) > 0 {
		before := len(args)
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		// flag.Parse stops at the first non-flag token or at a "--" that it
		// consumes. If the last token it consumed was "--", the terminator
		// was hit and everything remaining is positional.
		consumed := args[:before-len(rest)]
		if n := len(consumed); n > 0 && consumed[n-1] == "--" {
			return append(pos, rest...), nil
		}
		if len(rest) == 0 {
			return pos, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
	return pos, nil
}

func cmdDiff(opts *options, gh *ghClient) error {
	c, err := compute(opts, gh)
	if err != nil {
		return err
	}
	fmt.Printf("%s#%d  %s\n", c.Repo, c.PR, c.Title)
	switch {
	case c.FullBase:
		fmt.Printf("  base version: PR base (whole PR)\n")
	case c.BaseFromReview:
		fmt.Printf("  base version: %s (your last review)\n", short(c.HeadT, 12))
	default:
		fmt.Printf("  base version: %s\n", short(c.HeadT, 12))
	}
	fmt.Printf("  target      : %s\n", short(c.HeadNow, 12))
	fmt.Printf("  branch base : %s -> %s\n", short(c.BaseT, 12), short(c.BaseNow, 12))
	if len(c.Conflicts) > 0 {
		fmt.Printf("  !! conflicts: %s\n", strings.Join(c.Conflicts, ", "))
	}
	fmt.Println()
	if strings.TrimSpace(c.DiffText) == "" {
		fmt.Println("No changes between the selected versions.")
	} else {
		os.Stdout.WriteString(c.DiffText)
	}
	return nil
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
