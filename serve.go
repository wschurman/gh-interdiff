package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/browser"
)

// frame-ancestors does not inherit from default-src, so it is named
// explicitly to keep the page out of any frame.
const cspHeader = "default-src 'none'; style-src 'unsafe-inline'; " +
	"script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'"

const tokenHeader = "X-PR-Since-Token"

// server binds a viewContext and a per-run secret to the request handlers.
// The secret defends the localhost server on two fronts: it is required on
// every request, so another origin reaching the port via DNS rebinding (which
// forges Host but cannot read the token) is rejected, and it is required on
// /comment, so a cross-site form POST cannot act as the user.
type server struct {
	ctx   *viewContext
	gh    *ghClient
	login string
	token string
	host  string // the exact authority the browser must send
}

func cmdServe(opts *options, gh *ghClient) error {
	ctx, err := compute(opts, gh)
	if err != nil {
		return err
	}
	login, err := gh.currentLogin()
	if err != nil {
		return err
	}

	tok, err := newToken()
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+fmt.Sprint(opts.port))
	if err != nil {
		return err
	}
	host := fmt.Sprintf("127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)

	srv := &server{ctx: ctx, gh: gh, login: login, token: tok, host: host}
	page := renderPage(ctx, tok)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !srv.authorized(w, r) {
			return
		}
		if r.URL.Path != "/" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			send(w, http.StatusNotFound, "not found", "text/plain")
			return
		}
		send(w, http.StatusOK, page, "text/html; charset=utf-8")
	})
	mux.HandleFunc("/comment", func(w http.ResponseWriter, r *http.Request) {
		if !srv.authorized(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			send(w, http.StatusNotFound, "{}", "application/json")
			return
		}
		if err := srv.handleComment(r); err != nil {
			sendJSON(w, map[string]any{"error": err.Error()})
			return
		}
		sendJSON(w, map[string]any{"ok": true, "login": login})
	})

	url := fmt.Sprintf("http://%s/?t=%s", host, tok)

	fileThreadN := 0
	for _, ts := range ctx.FileThreads {
		fileThreadN += len(ts)
	}
	fmt.Printf("%s#%d  %s\n", ctx.Repo, ctx.PR, ctx.Title)
	fmt.Printf("%d file(s) changed since %s; %d thread(s) inline, %d above files, %d in margin\n",
		len(ctx.Files), short(ctx.HeadT, 12),
		len(ctx.InlineThreads), fileThreadN, len(ctx.MarginThreads))
	fmt.Printf("serving %s   (ctrl-c to stop)\n", url)

	if !opts.noOpen {
		b := browser.New("", os.Stdout, os.Stderr)
		go func() {
			time.Sleep(400 * time.Millisecond)
			b.Browse(url)
		}()
	}
	httpSrv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return httpSrv.Serve(ln)
}

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// authorized enforces the Host and token checks shared by every route. It
// writes the error response itself and returns false when the request must be
// rejected.
func (s *server) authorized(w http.ResponseWriter, r *http.Request) bool {
	// Reject a forged Host (DNS rebinding). Only the two loopback authorities
	// this server can legitimately be reached at are accepted.
	if r.Host != s.host && r.Host != loopbackAlias(s.host) {
		send(w, http.StatusForbidden, "bad host", "text/plain")
		return false
	}
	// The token proves the request came from a page we served. GET carries it
	// in the query string; the page's fetch echoes it in a header.
	got := r.URL.Query().Get("t")
	if got == "" {
		got = r.Header.Get(tokenHeader)
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		send(w, http.StatusForbidden, "bad token", "text/plain")
		return false
	}
	return true
}

// loopbackAlias returns the "localhost:<port>" spelling of a "127.0.0.1:<port>"
// authority, so a user who edits the URL host still works.
func loopbackAlias(host string) string {
	if _, port, err := net.SplitHostPort(host); err == nil {
		return "localhost:" + port
	}
	return host
}

func (s *server) handleComment(r *http.Request) error {
	// Require a JSON content type. A cross-site <form> POST cannot set this
	// without triggering a CORS preflight, which this server never approves.
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return fmt.Errorf("expected application/json")
	}
	r.Body = http.MaxBytesReader(nil, r.Body, 100_000)
	var d struct {
		Path string `json:"path"`
		Line int    `json:"line"`
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		return fmt.Errorf("bad request: %v", err)
	}
	if strings.TrimSpace(d.Body) == "" || d.Path == "" || d.Line <= 0 {
		return fmt.Errorf("empty comment")
	}
	// Only accept a path/line pair that exists in the rendered diff.
	valid := false
	for _, f := range s.ctx.Files {
		if f.Path != d.Path {
			continue
		}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.New == d.Line {
					valid = true
				}
			}
		}
	}
	if !valid {
		return fmt.Errorf("%s:%d is not a line in this diff", d.Path, d.Line)
	}
	return postComment(s.gh, s.ctx.Repo, s.ctx.PR, s.ctx.HeadNow, d.Path, d.Line, d.Body)
}

func send(w http.ResponseWriter, code int, body, ctype string) {
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Security-Policy", cspHeader)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write([]byte(body))
}

func sendJSON(w http.ResponseWriter, v map[string]any) {
	b, _ := json.Marshal(v)
	send(w, http.StatusOK, string(b), "application/json")
}
