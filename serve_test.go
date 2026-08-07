package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
	return &server{ctx: ctx, login: "me", token: "secrettoken", host: "127.0.0.1:1234"}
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
