package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/repository"
)

type ghClient struct {
	rest  *api.RESTClient
	gql   *api.GraphQLClient
	login string

	prMu    sync.Mutex
	prCache map[string]*prInfo
}

func newGHClient() (*ghClient, error) {
	rest, err := api.DefaultRESTClient()
	if err != nil {
		return nil, err
	}
	gql, err := api.DefaultGraphQLClient()
	if err != nil {
		return nil, err
	}
	return &ghClient{rest: rest, gql: gql}, nil
}

func (g *ghClient) currentLogin() (string, error) {
	if g.login != "" {
		return g.login, nil
	}
	var u struct {
		Login string `json:"login"`
	}
	if err := g.rest.Get("user", &u); err != nil {
		return "", err
	}
	g.login = u.Login
	return g.login, nil
}

func resolveRepo(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	r, err := repository.Current()
	if err != nil {
		return "", err
	}
	return r.Owner + "/" + r.Name, nil
}

func paginate[T any](g *ghClient, path string) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		var batch []T
		url := fmt.Sprintf("%s%sper_page=100&page=%d", path, sep, page)
		dbg("GET %s", url)
		if err := g.rest.Get(url, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			return all, nil
		}
	}
}

type prInfo struct {
	Title string `json:"title"`
	Head  struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// fetchPR returns PR metadata, memoized per (repo, pr) so the startup
// prefetch and the later compute do not fetch the same PR twice.
func fetchPR(g *ghClient, repo string, pr int) (*prInfo, error) {
	key := fmt.Sprintf("%s#%d", repo, pr)
	g.prMu.Lock()
	if info, ok := g.prCache[key]; ok {
		g.prMu.Unlock()
		return info, nil
	}
	g.prMu.Unlock()

	var info prInfo
	path := fmt.Sprintf("repos/%s/pulls/%d", repo, pr)
	dbg("GET %s", path)
	if err := g.rest.Get(path, &info); err != nil {
		return nil, err
	}
	dbg("PR #%d: head=%s base=%s title=%q", pr, short(info.Head.SHA, 12), info.Base.Ref, info.Title)

	g.prMu.Lock()
	if g.prCache == nil {
		g.prCache = map[string]*prInfo{}
	}
	g.prCache[key] = &info
	g.prMu.Unlock()
	return &info, nil
}

type review struct {
	CommitID    string `json:"commit_id"`
	State       string `json:"state"`
	SubmittedAt string `json:"submitted_at"`
	User        struct {
		Login string `json:"login"`
	} `json:"user"`
}

func fetchReviews(g *ghClient, repo string, pr int) ([]review, error) {
	return paginate[review](g, fmt.Sprintf("repos/%s/pulls/%d/reviews", repo, pr))
}

// resolveLogin turns the --reviewer value into a concrete login ("@me" -> the
// authenticated user).
func (g *ghClient) resolveLogin(reviewer string) (string, error) {
	if reviewer == "@me" {
		return g.currentLogin()
	}
	return reviewer, nil
}

// lastReviewedHeadFrom returns the head SHA at login's most recent submitted
// review, or "" when they have not reviewed.
func lastReviewedHeadFrom(reviews []review, login string) string {
	var mine []review
	for _, r := range reviews {
		if r.CommitID != "" && r.User.Login == login && r.State != "PENDING" {
			mine = append(mine, r)
		}
	}
	if len(mine) == 0 {
		return ""
	}
	sort.SliceStable(mine, func(i, j int) bool {
		return mine[i].SubmittedAt < mine[j].SubmittedAt
	})
	return mine[len(mine)-1].CommitID
}

// lastReviewedHead returns the PR head SHA at the reviewer's most recent
// submitted review, or "" when the reviewer has not reviewed the PR.
func lastReviewedHead(g *ghClient, repo string, pr int, reviewer string) (string, error) {
	reviews, err := fetchReviews(g, repo, pr)
	if err != nil {
		return "", err
	}
	login, err := g.resolveLogin(reviewer)
	if err != nil {
		return "", err
	}
	return lastReviewedHeadFrom(reviews, login), nil
}

func fetchComments(g *ghClient, repo string, pr int) ([]*comment, error) {
	return paginate[*comment](g, fmt.Sprintf("repos/%s/pulls/%d/comments", repo, pr))
}

func postComment(g *ghClient, repo string, pr int, headNow, path string, line int, body string) error {
	payload, err := json.Marshal(map[string]any{
		"body":      body,
		"commit_id": headNow,
		"path":      path,
		"line":      line,
		"side":      "RIGHT",
	})
	if err != nil {
		return err
	}
	out := map[string]any{}
	dbg("POST comment on %s#%d %s:%d @ %s", repo, pr, path, line, short(headNow, 12))
	return g.rest.Post(fmt.Sprintf("repos/%s/pulls/%d/comments", repo, pr),
		bytes.NewReader(payload), &out)
}
