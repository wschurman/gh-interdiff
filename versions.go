package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var versionRefRE = regexp.MustCompile(`^[vV](\d+)$`)

// isVersionRef reports whether s is a "vN" version label rather than a SHA.
func isVersionRef(s string) bool { return versionRefRE.MatchString(s) }

// resolveVersionRef maps a "vN" label to its head SHA using the version list.
func resolveVersionRef(vs []version, ref string) (string, error) {
	m := versionRefRE.FindStringSubmatch(ref)
	n, _ := strconv.Atoi(m[1])
	if n < 1 || n > len(vs) {
		return "", fmt.Errorf("no version %s (the PR has v1..v%d)", ref, len(vs))
	}
	return vs[n-1].SHA, nil
}

// Version marker labels shown as pills in the picker.
const (
	labelLastReview = "Your last review"
	labelLatest     = "Latest"
)

// version is one head the PR pointed at over its lifetime — a reviewable
// snapshot, the same idea as a Graphite "version".
type version struct {
	SHA       string
	When      string // RFC3339, best-effort
	Label     string // "latest", "your last review", or ""
	Available bool   // the commit object is present locally
}

// tlNode is one GraphQL timeline node (a commit or a force-push).
type tlNode struct {
	Typename string `json:"__typename"`
	Commit   struct {
		OID           string `json:"oid"`
		CommittedDate string `json:"committedDate"`
	} `json:"commit"`
	CreatedAt   string `json:"createdAt"`
	AfterCommit struct {
		OID string `json:"oid"`
	} `json:"afterCommit"`
}

// timelineResp mirrors the GraphQL shape we query below.
type timelineResp struct {
	Repository struct {
		PullRequest struct {
			HeadRefOid    string `json:"headRefOid"`
			TimelineItems struct {
				Nodes []tlNode `json:"nodes"`
			} `json:"timelineItems"`
		} `json:"pullRequest"`
	} `json:"repository"`
}

type candidate struct{ sha, when string }

// reconstructHeads turns the timeline into an ordered, deduplicated list of
// version heads. A run of consecutive added commits collapses to its tip (one
// push); each force-push contributes its resulting head; the current head is
// always last.
func reconstructHeads(nodes []tlNode, headOid string) []candidate {
	var cands []candidate
	seen := map[string]bool{}
	add := func(sha, when string) {
		if sha == "" || seen[sha] {
			return
		}
		seen[sha] = true
		cands = append(cands, candidate{sha, when})
	}
	for i := 0; i < len(nodes); i++ {
		switch nodes[i].Typename {
		case "PullRequestCommit":
			j := i
			for j+1 < len(nodes) && nodes[j+1].Typename == "PullRequestCommit" {
				j++
			}
			add(nodes[j].Commit.OID, nodes[j].Commit.CommittedDate)
			i = j
		case "HeadRefForcePushedEvent":
			add(nodes[i].AfterCommit.OID, nodes[i].CreatedAt)
		}
	}
	add(headOid, "")
	return cands
}

const timelineQuery = `query($owner:String!,$repo:String!,$pr:Int!){
  repository(owner:$owner,name:$repo){
    pullRequest(number:$pr){
      headRefOid
      timelineItems(first:250, itemTypes:[PULL_REQUEST_COMMIT,HEAD_REF_FORCE_PUSHED_EVENT]){
        nodes{
          __typename
          ... on PullRequestCommit{ commit{ oid committedDate } }
          ... on HeadRefForcePushedEvent{ createdAt afterCommit{ oid } }
        }
      }
    }
  }
}`

// listVersions reconstructs the PR's version history from the GitHub timeline.
//
// Each force-push yields a head directly (its afterCommit). A run of
// consecutive added commits is one push, whose head is the last commit in the
// run. The current head is always the final version. GitHub exposes no
// push-level record, so this is a best-effort reconstruction: rapid
// single-commit pushes may merge, but every rebase/amend boundary is captured.
func listVersions(g *ghClient, repo string, pr int, remote, reviewer string) ([]version, error) {
	owner, name, ok := splitRepo(repo)
	if !ok {
		return nil, fmt.Errorf("invalid repository %q", repo)
	}
	dbg("graphql: timeline for %s/%s#%d", owner, name, pr)
	var resp timelineResp
	err := g.gql.Do(timelineQuery, map[string]interface{}{
		"owner": owner, "repo": name, "pr": pr,
	}, &resp)
	if err != nil {
		return nil, err
	}
	prData := resp.Repository.PullRequest
	cands := reconstructHeads(prData.TimelineItems.Nodes, prData.HeadRefOid)
	dbg("timeline: %d node(s) -> %d version head(s)",
		len(prData.TimelineItems.Nodes), len(cands))

	// Make the heads available and record which resolved.
	shas := make([]string, len(cands))
	for i, c := range cands {
		shas[i] = c.sha
	}
	fetchShas(remote, pr, shas)

	reviewed, _ := lastReviewedHead(g, repo, pr, reviewer)

	out := make([]version, len(cands))
	for i, c := range cands {
		v := version{SHA: c.sha, When: c.when, Available: haveObject(c.sha)}
		if c.sha == prData.HeadRefOid {
			v.Label = labelLatest
		}
		if c.sha == reviewed {
			v.Label = labelLastReview
		}
		out[i] = v
	}
	return out, nil
}

func splitRepo(repo string) (owner, name string, ok bool) {
	parts := strings.SplitN(repo, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// formatWhen renders an RFC3339 timestamp as a compact local date-time, or ""
// when it cannot be parsed.
func formatWhen(iso string) string {
	if iso == "" {
		return ""
	}
	ts, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	return ts.Local().Format("2006-01-02 15:04")
}

func cmdListVersions(opts *options, gh *ghClient) error {
	repo, err := resolveRepo(opts.repo)
	if err != nil {
		return err
	}
	remote := resolveRemote(opts.remote, repo)
	vs, err := listVersions(gh, repo, opts.pr, remote, opts.reviewer)
	if err != nil {
		return err
	}
	if len(vs) == 0 {
		fmt.Printf("no versions found for %s#%d\n", repo, opts.pr)
		return nil
	}
	fmt.Printf("versions of %s#%d (oldest first):\n", repo, opts.pr)
	for i, v := range vs {
		note := ""
		if v.Label != "" {
			note = "  (" + v.Label + ")"
		}
		if !v.Available {
			note += "  [unavailable]"
		}
		when := formatWhen(v.When)
		fmt.Printf("  v%-3d %s  %-16s%s\n", i+1, short(v.SHA, 12), when, note)
	}
	fmt.Println("\nDiff any two with: gh interdiff --base v1 --target v3 (or pass SHAs)")
	return nil
}
