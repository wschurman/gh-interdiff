package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const refNS = "refs/interdiff"

var shaRE = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// validSHA reports whether s is a plausible git object name. Values that reach
// git as bare arguments (commit SHAs from the GitHub API, --base input) are
// checked against this so a leading "-" cannot turn into a git option.
func validSHA(s string) bool {
	return shaRE.MatchString(s)
}

// gitRaw runs git and captures output without failing on non-zero exit.
func gitRaw(args ...string) (stdout, stderr string, code int) {
	start := time.Now()
	cmd := exec.Command("git", args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
			errb.WriteString(err.Error())
		}
	}
	if debugEnabled {
		dbg("git %s -> exit %d (%s)", strings.Join(args, " "), code,
			time.Since(start).Round(time.Millisecond))
	}
	return out.String(), errb.String(), code
}

// git runs git and returns an error on non-zero exit.
func git(args ...string) (string, error) {
	out, errOut, code := gitRaw(args...)
	if code != 0 {
		head := args
		if len(head) > 4 {
			head = head[:4]
		}
		return "", fmt.Errorf("git %s...\n%s",
			strings.Join(head, " "), strings.TrimSpace(errOut))
	}
	return out, nil
}

// resolveRemote picks the git remote to fetch from. An explicit value wins;
// otherwise it finds the remote whose URL points at repo (owner/name), so a
// fork checkout (origin=fork, upstream=base) fetches the PR's pull ref from
// the base repo where it actually exists. It falls back to "origin".
func resolveRemote(explicit, repo string) string {
	if explicit != "" {
		return explicit
	}
	if r := remoteForRepo(repo); r != "" {
		return r
	}
	return "origin"
}

func remoteForRepo(repo string) string {
	out, err := git("remote")
	if err != nil {
		return ""
	}
	want := strings.ToLower(repo)
	for _, name := range strings.Fields(out) {
		u, _, code := gitRaw("remote", "get-url", name)
		if code != 0 {
			continue
		}
		if strings.ToLower(repoFromURL(strings.TrimSpace(u))) == want {
			return name
		}
	}
	return ""
}

// repoFromURL extracts "owner/name" from a git remote URL. It handles the
// https://, ssh://, and scp-like git@host:owner/name forms.
func repoFromURL(u string) string {
	u = strings.TrimSuffix(u, ".git")
	u = strings.TrimPrefix(u, "ssh://")
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimPrefix(u, "http://")
	u = strings.TrimPrefix(u, "git://")
	// scp-like syntax: git@host:owner/name
	if i := strings.Index(u, ":"); i >= 0 && !strings.Contains(u[:i], "/") {
		u = u[i+1:]
	}
	if at := strings.LastIndex(u, "@"); at >= 0 {
		u = u[at+1:]
	}
	parts := strings.Split(u, "/")
	if len(parts) >= 2 {
		return parts[len(parts)-2] + "/" + parts[len(parts)-1]
	}
	return u
}

func mergeBase(a, b string) (string, error) {
	out, err := git("merge-base", a, b)
	return strings.TrimSpace(out), err
}

// normalize replays headT's content onto baseNow as one 3-way merge.
// It returns the resulting tree OID and the list of conflicted paths.
func normalize(headT, baseT, baseNow string) (string, []string, error) {
	out, errOut, _ := gitRaw("merge-tree", "--write-tree", "--messages",
		"--name-only", "--merge-base="+baseT, baseNow, headT)
	if strings.TrimSpace(out) == "" {
		return "", nil, fmt.Errorf("merge-tree produced no output:\n%s",
			strings.TrimSpace(errOut))
	}
	block := strings.SplitN(out, "\n\n", 2)[0]
	lines := strings.Split(block, "\n")
	tree := strings.TrimSpace(lines[0])
	var conflicts []string
	for _, ln := range lines[1:] {
		if s := strings.TrimSpace(ln); s != "" {
			conflicts = append(conflicts, s)
		}
	}
	return tree, conflicts, nil
}

// incrementalDiff diffs tree against headNow. globExcludes are treated as git
// glob pathspecs; litExcludes are attacker-controlled exact paths, so they use
// literal magic and cannot smuggle pathspec magic of their own.
func incrementalDiff(tree, headNow string, globExcludes, litExcludes []string) (string, error) {
	args := []string{"diff", "--find-renames", tree, headNow, "--"}
	for _, p := range globExcludes {
		args = append(args, ":(exclude)"+p)
	}
	for _, p := range litExcludes {
		args = append(args, ":(exclude,literal)"+p)
	}
	return git(args...)
}

func pinRef(sha string, pr int) error {
	// The ref name embeds sha; require it to be a plain object name so it
	// cannot inject ref-path components (defense in depth — callers pass real
	// commit SHAs).
	if !validSHA(sha) {
		return nil
	}
	_, err := git("update-ref", fmt.Sprintf("%s/%d/%s", refNS, pr, sha), sha)
	return err
}

func haveObject(sha string) bool {
	_, _, code := gitRaw("cat-file", "-e", sha+"^{commit}")
	return code == 0
}

// fetchShas makes the given commits available locally and pins each one that
// is present, so a later force-push cannot garbage-collect them.
func fetchShas(remote string, pr int, shas []string) error {
	missing := false
	for _, s := range shas {
		if !haveObject(s) {
			missing = true
			break
		}
	}
	if missing {
		gitRaw("fetch", "--quiet", remote, fmt.Sprintf("refs/pull/%d/head", pr))
		for _, s := range shas {
			if !haveObject(s) && validSHA(s) {
				// --end-of-options keeps a SHA that begins with "-" from being
				// parsed as a git option.
				gitRaw("fetch", "--quiet", remote, "--end-of-options", s)
			}
		}
	}
	for _, s := range shas {
		if haveObject(s) {
			if err := pinRef(s, pr); err != nil {
				return err
			}
		}
	}
	return nil
}
