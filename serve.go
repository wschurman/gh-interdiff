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
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/browser"
)

// frame-ancestors does not inherit from default-src, so it is named
// explicitly to keep the page out of any frame.
const cspHeader = "default-src 'none'; style-src 'unsafe-inline'; " +
	"script-src 'unsafe-inline'; connect-src 'self'; img-src data:; " +
	"frame-ancestors 'none'"

const tokenHeader = "X-Interdiff-Token"

// server binds the shared state and a per-run secret to the request handlers.
// The secret defends the localhost server on two fronts: it is required on
// every request, so another origin reaching the port via DNS rebinding (which
// forges Host but cannot read the token) is rejected, and it is required on
// /comment, so a cross-site form POST cannot act as the user.
//
// The view is recomputed per (base, target) selection and cached, so switching
// versions in the picker is cheap after the first visit.
type server struct {
	opts     *options
	gh       *ghClient
	login    string
	token    string
	host     string // the exact authority the browser must send
	versions []version
	allowed  map[string]bool // SHAs a request may select as base/target

	// loadRepo/loadPR/loadTitle are set once before serving starts and then
	// only read, so they need no lock.
	loadRepo  string
	loadPR    int
	loadTitle string

	// autoExit makes the process exit once the browser we opened is closed.
	// Set only when we actually opened a browser (not with --no-open).
	autoExit bool

	// computeMu serializes the git work in compute() (git is not safe to run
	// concurrently in one repo) WITHOUT holding mu, so status()/selection()
	// stay responsive and the loading page shows while a compute is running.
	computeMu sync.Mutex

	// mu guards the fields below. Held only for short critical sections.
	mu      sync.Mutex
	ready   bool
	loadErr error
	cache   map[[2]string]*viewContext
	alive   int // open /alive connections (browser tabs)
}

// aliveGrace is how long the server waits after the last browser tab drops
// before exiting. It must comfortably exceed the loading page's reload
// interval and any version-switch navigation so those brief gaps don't quit.
const aliveGrace = 3 * time.Second

func cmdServe(opts *options, gh *ghClient) error {
	login, err := gh.currentLogin()
	if err != nil {
		return err
	}
	tok, err := newToken()
	if err != nil {
		return err
	}

	// Fast prefetch: resolve the repo and fetch the PR (one API call) so the
	// loading page can show the title immediately. The heavy work is deferred.
	repo, err := resolveRepo(opts.repo)
	if err != nil {
		return err
	}
	remote := resolveRemote(opts.remote, repo)
	pr, err := fetchPR(gh, repo, opts.pr)
	if err != nil {
		return err
	}

	srv := &server{
		opts: opts, gh: gh, login: login, token: tok,
		allowed:   map[string]bool{},
		cache:     map[[2]string]*viewContext{},
		loadRepo:  repo,
		loadPR:    opts.pr,
		loadTitle: pr.Title,
		autoExit:  !opts.noOpen,
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+fmt.Sprint(opts.port))
	if err != nil {
		return err
	}
	srv.host = fmt.Sprintf("127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)

	mux := http.NewServeMux()
	mux.HandleFunc("/", srv.handlePage)
	mux.HandleFunc("/comment", srv.handleCommentRoute)
	mux.HandleFunc("/alive", srv.handleAlive)

	url := fmt.Sprintf("http://%s/?t=%s", srv.host, tok)
	fmt.Printf("%s#%d  %s\n", repo, opts.pr, pr.Title)
	fmt.Printf("serving %s   (ctrl-c to stop)\n", url)

	// Open the browser now, onto the loading page.
	if !opts.noOpen {
		b := browser.New("", os.Stdout, os.Stderr)
		go func() {
			time.Sleep(400 * time.Millisecond)
			b.Browse(url)
		}()
	}
	// Compute the default view and version list in the background.
	go srv.warmup(repo, remote)

	httpSrv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return httpSrv.Serve(ln)
}

// warmup computes the default view and enumerates versions, then marks the
// server ready. It runs in a goroutine so the browser opens immediately.
func (s *server) warmup(repo, remote string) {
	ctx, err := s.viewFor("", "")
	if err != nil {
		s.mu.Lock()
		s.loadErr = err
		s.ready = true
		s.mu.Unlock()
		fmt.Fprintf(os.Stderr, "interdiff: %v\n", err)
		return
	}

	// The version list powers the picker and bounds which SHAs a request may
	// select. Best-effort: if it fails, the picker falls back to two heads.
	var versions []version
	if vs, verr := listVersions(s.gh, repo, s.opts.pr, remote, s.opts.reviewer); verr != nil {
		fmt.Fprintf(os.Stderr, "interdiff: version picker unavailable: %v\n", verr)
	} else if len(vs) == 0 {
		fmt.Fprintln(os.Stderr, "interdiff: version picker unavailable: no versions found in the PR timeline")
	} else {
		versions = vs
	}
	if len(versions) == 0 {
		if rev, _ := lastReviewedHead(s.gh, repo, s.opts.pr, s.opts.reviewer); rev != "" {
			versions = append(versions, version{SHA: rev, Label: labelLastReview, Available: haveObject(rev)})
		}
		if ctx.HeadNow != "" {
			versions = append(versions, version{SHA: ctx.HeadNow, Label: labelLatest, Available: haveObject(ctx.HeadNow)})
		}
	}

	s.mu.Lock()
	s.versions = versions
	for _, v := range versions {
		s.allowed[v.SHA] = true
	}
	s.allowed[ctx.HeadNow] = true
	s.ready = true
	s.mu.Unlock()

	switch {
	case ctx.FullBase && s.opts.base == "":
		fmt.Println("base: PR base (whole PR; no submitted review of yours found)")
	case ctx.FullBase:
		fmt.Println("base: PR base (whole PR)")
	case ctx.BaseFromReview:
		fmt.Printf("base: %s (your last review)\n", short(ctx.HeadT, 12))
	default:
		fmt.Printf("base: %s\n", short(ctx.HeadT, 12))
	}
	fileThreadN := 0
	for _, ts := range ctx.FileThreads {
		fileThreadN += len(ts)
	}
	fmt.Printf("%d file(s) changed; %d thread(s) inline, %d above files, %d in margin\n",
		len(ctx.Files), len(ctx.InlineThreads), fileThreadN, len(ctx.MarginThreads))
}

// status reports whether the background warmup has finished and any fatal
// error it hit.
func (s *server) status() (ready bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready, s.loadErr
}

// viewFor returns the view for a (base, target) selection, computing and
// caching it on first use. An empty string keeps the CLI-provided default for
// that side (adaptive base / current head), so --base/--target/--since-last-
// review still shape the first view; a non-empty value is a picker selection
// that overrides it. Access is serialized: compute shells out to git in the
// shared repo, which is not safe to run concurrently.
func (s *server) viewFor(base, target string) (*viewContext, error) {
	key := [2]string{base, target}
	if ctx := s.cached(key); ctx != nil {
		dbg("view base=%q target=%q: cache hit", base, target)
		return s.withVersions(ctx), nil
	}
	// Serialize the git work, but NOT under mu, so status()/selection() stay
	// responsive while a compute runs.
	s.computeMu.Lock()
	defer s.computeMu.Unlock()
	// Another compute may have populated the cache while we waited for the lock.
	if ctx := s.cached(key); ctx != nil {
		return s.withVersions(ctx), nil
	}
	dbg("view base=%q target=%q: computing", base, target)
	o := *s.opts
	if base != "" {
		o.base = base
	}
	if target != "" {
		o.target = target
	}
	ctx, err := compute(&o, s.gh)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.cache[key] = ctx
	// Also cache under the resolved endpoints so a later request that names
	// them explicitly (the comment POST does) hits the cache.
	s.cache[[2]string{ctx.HeadT, ctx.HeadNow}] = ctx
	s.mu.Unlock()
	return s.withVersions(ctx), nil
}

func (s *server) cached(key [2]string) *viewContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache[key]
}

// withVersions returns a shallow copy of ctx with the current version list
// attached. The cached *viewContext is never mutated, so concurrent renders of
// the same view do not race on its Versions field.
func (s *server) withVersions(ctx *viewContext) *viewContext {
	s.mu.Lock()
	v := s.versions
	s.mu.Unlock()
	c := *ctx
	c.Versions = v
	return &c
}

// selection reads and validates the base/target query parameters. Empty
// (the default view) is always allowed; the base may also be the "base"
// sentinel (full PR); any other value must be a known version SHA. The target
// is always a head, never the sentinel.
func (s *server) selection(r *http.Request) (base, target string, err error) {
	q := r.URL.Query()
	base, target = q.Get("base"), q.Get("target")
	if !s.baseAllowed(base) {
		return "", "", fmt.Errorf("unknown base version %q", base)
	}
	if target != "" && !s.allowedSHA(target) {
		return "", "", fmt.Errorf("unknown target version %q", target)
	}
	return base, target, nil
}

func (s *server) baseAllowed(base string) bool {
	return base == "" || base == fullBaseRef || s.allowedSHA(base)
}

// allowedSHA reports whether sha may be selected. It locks because the allowed
// set is populated by the background warmup while requests are being served.
func (s *server) allowedSHA(sha string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allowed[sha]
}

func (s *server) handlePage(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	if r.URL.Path != "/" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		send(w, http.StatusNotFound, "not found", "text/plain")
		return
	}
	base, target, err := s.selection(r)
	if err != nil {
		send(w, http.StatusBadRequest, esc(err.Error()), "text/plain")
		return
	}
	// Until the background warmup finishes, the default view shows a loading
	// page that reloads itself; the computed page replaces it once ready.
	if base == "" && target == "" {
		if ready, lerr := s.status(); !ready {
			send(w, http.StatusOK, renderLoading(s.loadRepo, s.loadPR, s.loadTitle),
				"text/html; charset=utf-8")
			return
		} else if lerr != nil {
			send(w, http.StatusOK, renderError(s.loadRepo, s.loadPR, s.loadTitle, lerr.Error()),
				"text/html; charset=utf-8")
			return
		}
	}
	ctx, err := s.viewFor(base, target)
	if err != nil {
		send(w, http.StatusInternalServerError, esc(err.Error()), "text/plain")
		return
	}
	send(w, http.StatusOK, renderPage(ctx, s.token), "text/html; charset=utf-8")
}

func (s *server) handleCommentRoute(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		send(w, http.StatusNotFound, "{}", "application/json")
		return
	}
	if err := s.handleComment(r); err != nil {
		sendJSON(w, map[string]any{"error": err.Error()})
		return
	}
	sendJSON(w, map[string]any{"ok": true, "login": s.login})
}

// handleAlive holds one request open per browser tab. When the tab closes (or
// navigates), the connection drops and the request context is cancelled; once
// the last tab is gone for aliveGrace, the process exits. Disabled (returns at
// once) when --no-open left the server for manual/headless use.
func (s *server) handleAlive(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	if !s.autoExit {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mu.Lock()
	s.alive++
	s.mu.Unlock()

	<-r.Context().Done() // the tab closed or navigated away

	s.mu.Lock()
	s.alive--
	gone := s.alive == 0
	s.mu.Unlock()
	if gone {
		time.AfterFunc(aliveGrace, func() {
			s.mu.Lock()
			n := s.alive
			s.mu.Unlock()
			if n == 0 {
				fmt.Println("\nbrowser closed; exiting.")
				os.Exit(0)
			}
		})
	}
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
		Path   string `json:"path"`
		Line   int    `json:"line"`
		Body   string `json:"body"`
		Base   string `json:"base"`
		Target string `json:"target"`
	}
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		return fmt.Errorf("bad request: %v", err)
	}
	if strings.TrimSpace(d.Body) == "" || d.Path == "" || d.Line <= 0 {
		return fmt.Errorf("empty comment")
	}
	// Resolve the view the comment was written against so it is validated and
	// posted against the correct target head.
	if !s.baseAllowed(d.Base) || (d.Target != "" && !s.allowedSHA(d.Target)) {
		return fmt.Errorf("unknown version")
	}
	ctx, err := s.viewFor(d.Base, d.Target)
	if err != nil {
		return err
	}
	// Only accept a path/line pair that exists in the rendered diff.
	valid := false
	for _, f := range ctx.Files {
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
	return postComment(s.gh, ctx.Repo, ctx.PR, ctx.HeadNow, d.Path, d.Line, d.Body)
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
