package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func testServer() *server {
	ctx := &viewContext{
		Repo: "o/r", PR: 1, HeadNow: "deadbeef",
		Files: []*fileDiff{{
			Path:   "a.txt",
			Status: "modified",
			Hunks: []*hunk{{
				Lines: []diffLine{{"add", 0, 1, "x"}},
			}},
		}},
	}
	s := &server{
		login: "me", token: "secrettoken", host: "127.0.0.1:1234",
		opts:    &options{},
		allowed: map[string]bool{},
		cache:   map[[2]string]*viewContext{},
	}
	// Prime the default view so handleComment resolves it without computing.
	s.cache[[2]string{"", ""}] = ctx
	return s
}

func TestAuthorizedRejectsBadHost(t *testing.T) {
	s := testServer()
	r := httptest.NewRequest(http.MethodGet, "http://evil.tld/?t=secrettoken", nil)
	r.Host = "evil.tld"
	w := httptest.NewRecorder()
	if s.authorized(w, r) {
		t.Fatal("a forged Host must be rejected")
	}
	if w.Code != http.StatusForbidden {
		t.Errorf("code = %d, want 403", w.Code)
	}
}

func TestAuthorizedRejectsBadToken(t *testing.T) {
	s := testServer()
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/?t=wrong", nil)
	r.Host = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	if s.authorized(w, r) {
		t.Fatal("a wrong token must be rejected")
	}
}

func TestAuthorizedAcceptsTokenAndHost(t *testing.T) {
	s := testServer()
	for _, host := range []string{"127.0.0.1:1234", "localhost:1234"} {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+"/?t=secrettoken", nil)
		r.Host = host
		w := httptest.NewRecorder()
		if !s.authorized(w, r) {
			t.Errorf("host %q with the right token must be accepted", host)
		}
	}
}

func TestAuthorizedTokenViaHeader(t *testing.T) {
	s := testServer()
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/comment", nil)
	r.Host = "127.0.0.1:1234"
	r.Header.Set(tokenHeader, "secrettoken")
	w := httptest.NewRecorder()
	if !s.authorized(w, r) {
		t.Fatal("a valid token in the header must be accepted")
	}
}

func TestHandleCommentRequiresJSON(t *testing.T) {
	s := testServer()
	r := httptest.NewRequest(http.MethodPost, "/comment",
		strings.NewReader(`{"path":"a.txt","line":1,"body":"hi"}`))
	r.Header.Set("Content-Type", "text/plain")
	if err := s.handleComment(r); err == nil || !strings.Contains(err.Error(), "application/json") {
		t.Fatalf("a non-JSON content type must be rejected, got %v", err)
	}
}

func TestHandleCommentRejectsOffDiffLine(t *testing.T) {
	s := testServer()
	r := httptest.NewRequest(http.MethodPost, "/comment",
		strings.NewReader(`{"path":"a.txt","line":99,"body":"hi"}`))
	r.Header.Set("Content-Type", "application/json")
	if err := s.handleComment(r); err == nil || !strings.Contains(err.Error(), "not a line") {
		t.Fatalf("a line outside the diff must be rejected, got %v", err)
	}
}

func TestSelectionValidatesVersions(t *testing.T) {
	s := testServer()
	s.allowed = map[string]bool{"aaa": true, "bbb": true}

	// Default view: no params, allowed.
	if b, tg, err := s.selection(httptest.NewRequest(http.MethodGet, "/", nil)); err != nil || b != "" || tg != "" {
		t.Errorf("empty selection should be allowed, got %q %q %v", b, tg, err)
	}
	// Known SHAs allowed.
	r := httptest.NewRequest(http.MethodGet, "/?base=aaa&target=bbb", nil)
	if b, tg, err := s.selection(r); err != nil || b != "aaa" || tg != "bbb" {
		t.Errorf("known versions should be allowed, got %q %q %v", b, tg, err)
	}
	// Unknown SHA rejected (prevents arbitrary fetches).
	r = httptest.NewRequest(http.MethodGet, "/?base=aaa&target=evil", nil)
	if _, _, err := s.selection(r); err == nil {
		t.Error("an unknown target version must be rejected")
	}
	// The "base" sentinel is allowed as a base (full PR)...
	r = httptest.NewRequest(http.MethodGet, "/?base=base&target=aaa", nil)
	if b, _, err := s.selection(r); err != nil || b != "base" {
		t.Errorf("the base sentinel should be allowed, got %q %v", b, err)
	}
	// ...but not as a target.
	r = httptest.NewRequest(http.MethodGet, "/?base=aaa&target=base", nil)
	if _, _, err := s.selection(r); err == nil {
		t.Error("the base sentinel must not be allowed as a target")
	}
}

// TestViewForReattachesVersions guards the startup-ordering bug where the
// default view is cached before versions are enumerated, leaving the picker
// empty. viewFor must attach the current version list even on a cache hit.
// TestServerConcurrentWarmup exercises the shared-state accesses that the
// background warmup and request handlers race on: reads via viewFor (cache
// hit), status, and the allowed set, concurrent with warmup-style writes. It
// is meaningful under `go test -race`.
func TestServerConcurrentWarmup(t *testing.T) {
	s := testServer() // primes cache[{"",""}]
	var wg sync.WaitGroup

	wg.Add(1)
	go func() { // simulate warmup populating shared state under the lock
		defer wg.Done()
		for i := 0; i < 5000; i++ {
			s.mu.Lock()
			s.versions = []version{{SHA: "aaa", Label: labelLatest}}
			s.allowed["aaa"] = true
			s.ready = true
			s.mu.Unlock()
		}
	}()
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 3000; i++ {
				s.viewFor("", "") // cache hit -> withVersions reads s.versions
				s.status()
				s.allowedSHA("aaa")
				s.baseAllowed("")
			}
		}()
	}
	wg.Wait()
}

func TestViewForReattachesVersions(t *testing.T) {
	s := testServer()
	cached := s.cache[[2]string{"", ""}] // primed by testServer, no Versions
	if len(cached.Versions) != 0 {
		t.Fatalf("precondition: cached ctx should start with no versions")
	}
	s.versions = []version{{SHA: "aaa", Label: "latest"}}

	ctx, err := s.viewFor("", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ctx.Versions) != 1 || ctx.Versions[0].SHA != "aaa" {
		t.Errorf("viewFor should attach the current versions on cache hit, got %+v", ctx.Versions)
	}
}

func TestValidSHA(t *testing.T) {
	good := []string{"deadbeef", "0123456789abcdef0123456789abcdef01234567"}
	bad := []string{"", "--upload-pack=x", "-rf", "z1234567", "abc", "../../etc"}
	for _, s := range good {
		if !validSHA(s) {
			t.Errorf("validSHA(%q) = false, want true", s)
		}
	}
	for _, s := range bad {
		if validSHA(s) {
			t.Errorf("validSHA(%q) = true, want false", s)
		}
	}
}
