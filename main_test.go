package main

import (
	"flag"
	"reflect"
	"testing"
)

func parseWith(args []string) ([]string, string, bool, error) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	var repo string
	var noOpen bool
	fs.StringVar(&repo, "repo", "", "")
	fs.BoolVar(&noOpen, "no-open", false, "")
	pos, err := parseInterleaved(fs, args)
	return pos, repo, noOpen, err
}

func TestParseInterleaved(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		pos    []string
		repo   string
		noOpen bool
	}{
		{"flag then positional", []string{"--repo", "o/r", "5"}, []string{"5"}, "o/r", false},
		{"positional then flag", []string{"5", "--no-open"}, []string{"5"}, "", true},
		{"positional between flags", []string{"--repo", "o/r", "5", "--no-open"}, []string{"5"}, "o/r", true},
		{"only positional", []string{"5"}, []string{"5"}, "", false},
		{"no args", nil, nil, "", false},
		{"terminator keeps flag-looking token positional",
			[]string{"--", "--no-open"}, []string{"--no-open"}, "", false},
		{"terminator after a positional",
			[]string{"5", "--", "--repo"}, []string{"5", "--repo"}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pos, repo, noOpen, err := parseWith(c.args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(pos, c.pos) {
				t.Errorf("pos = %#v, want %#v", pos, c.pos)
			}
			if repo != c.repo {
				t.Errorf("repo = %q, want %q", repo, c.repo)
			}
			if noOpen != c.noOpen {
				t.Errorf("noOpen = %v, want %v", noOpen, c.noOpen)
			}
		})
	}
}

func TestRepoFromURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/cli/go-gh.git":      "cli/go-gh",
		"https://github.com/cli/go-gh":          "cli/go-gh",
		"git@github.com:wschurman/universe.git": "wschurman/universe",
		"ssh://git@github.com/o/r.git":          "o/r",
		"git://github.com/o/r":                  "o/r",
		"https://ghe.example.com/team/proj.git": "team/proj",
	}
	for url, want := range cases {
		if got := repoFromURL(url); got != want {
			t.Errorf("repoFromURL(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestResolveRemotePrefersExplicit(t *testing.T) {
	if got := resolveRemote("upstream", "o/r"); got != "upstream" {
		t.Errorf("explicit remote should win, got %q", got)
	}
}
