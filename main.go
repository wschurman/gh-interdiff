// Command gh-pr-since reviews what changed in a GitHub PR since you last
// reviewed it, without base-branch churn.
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
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const usageText = `gh pr-since -- review what changed in a GitHub PR since you last reviewed it,
without base-branch churn.

Usage:
  gh pr-since diff  <pr> [flags]   print the incremental diff
  gh pr-since serve <pr> [flags]   open it in a browser, with comments
  gh pr-since pin   <pr> [flags]   pin the current head so a force-push cannot orphan it

Flags:
  --repo owner/name   repository (default: repo of the current directory)
  --remote name       git remote to fetch from (default: origin)
  --since SHA         head SHA at review time (default: your last submitted review)
  --reviewer LOGIN    whose last review anchors the diff (default: @me)
  --exclude GLOB      extra path glob to exclude (repeatable)
  --port N            serve: port to listen on (default: random)
  --no-open           serve: do not open a browser

Requires: git >= 2.38, gh CLI (authenticated).
`

type options struct {
	repo     string
	remote   string
	since    string
	reviewer string
	exclude  []string
	pr       int
	port     int
	noOpen   bool
}

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "pr-since: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usageText)
		return fmt.Errorf("missing command")
	}
	cmd := args[0]
	switch cmd {
	case "-h", "--help", "help":
		fmt.Print(usageText)
		return nil
	case "diff", "serve", "pin":
	default:
		fmt.Print(usageText)
		return fmt.Errorf("unknown command %q", cmd)
	}

	opts := &options{}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.Usage = func() { fmt.Print(usageText) }
	fs.StringVar(&opts.repo, "repo", "", "repository as owner/name")
	fs.StringVar(&opts.remote, "remote", "origin", "git remote to fetch from")
	var excl stringList
	if cmd == "diff" || cmd == "serve" {
		fs.StringVar(&opts.since, "since", "", "head SHA at review time")
		fs.StringVar(&opts.reviewer, "reviewer", "@me", "whose last review anchors the diff")
		fs.Var(&excl, "exclude", "extra path glob to exclude (repeatable)")
	}
	if cmd == "serve" {
		fs.IntVar(&opts.port, "port", 0, "port to listen on")
		fs.BoolVar(&opts.noOpen, "no-open", false, "do not open a browser")
	}

	pos, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return err
	}
	opts.exclude = excl
	if len(pos) != 1 {
		return fmt.Errorf("expected exactly one <pr> argument")
	}
	opts.pr, err = strconv.Atoi(pos[0])
	if err != nil {
		return fmt.Errorf("invalid PR number %q", pos[0])
	}

	gh, err := newGHClient()
	if err != nil {
		return err
	}
	switch cmd {
	case "diff":
		return cmdDiff(opts, gh)
	case "serve":
		return cmdServe(opts, gh)
	default:
		return cmdPin(opts, gh)
	}
}

// parseInterleaved parses flags that may appear before or after positional
// arguments, which the flag package does not support on its own.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		rest = fs.Args()[1:]
	}
}

func cmdDiff(opts *options, gh *ghClient) error {
	c, err := compute(opts, gh)
	if err != nil {
		return err
	}
	fmt.Printf("%s#%d  %s\n", c.Repo, c.PR, c.Title)
	fmt.Printf("  reviewed at : %s\n", short(c.HeadT, 12))
	fmt.Printf("  current head: %s\n", short(c.HeadNow, 12))
	fmt.Printf("  base moved  : %s -> %s\n", short(c.BaseT, 12), short(c.BaseNow, 12))
	if len(c.Conflicts) > 0 {
		fmt.Printf("  !! conflicts: %s\n", strings.Join(c.Conflicts, ", "))
	}
	fmt.Println()
	if strings.TrimSpace(c.DiffText) == "" {
		fmt.Printf("No substantive changes since your review "+
			"(rebase onto %s new commit(s) only).\n", c.NewCommits)
	} else {
		os.Stdout.WriteString(c.DiffText)
	}
	return nil
}

func cmdPin(opts *options, gh *ghClient) error {
	repo, err := resolveRepo(opts.repo)
	if err != nil {
		return err
	}
	pr, err := fetchPR(gh, repo, opts.pr)
	if err != nil {
		return err
	}
	head := pr.Head.SHA
	if err := fetchShas(opts.remote, opts.pr, []string{head}); err != nil {
		return err
	}
	fmt.Printf("pinned %s at %s/%d/%s\n", short(head, 12), refNS, opts.pr, head)
	return nil
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
