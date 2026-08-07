package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/browser"
)

const cspHeader = "default-src 'none'; style-src 'unsafe-inline'; " +
	"script-src 'unsafe-inline'; connect-src 'self'"

func cmdServe(opts *options, gh *ghClient) error {
	ctx, err := compute(opts, gh)
	if err != nil {
		return err
	}
	login, err := gh.currentLogin()
	if err != nil {
		return err
	}
	page := renderPage(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			send(w, http.StatusNotFound, "not found", "text/plain")
			return
		}
		send(w, http.StatusOK, page, "text/html; charset=utf-8")
	})
	mux.HandleFunc("/comment", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			send(w, http.StatusNotFound, "{}", "application/json")
			return
		}
		if err := handleComment(ctx, gh, r); err != nil {
			sendJSON(w, map[string]any{"error": err.Error()})
			return
		}
		sendJSON(w, map[string]any{"ok": true, "login": login})
	})

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", opts.port))
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port)

	fmt.Printf("%s#%d  %s\n", ctx.Repo, ctx.PR, ctx.Title)
	fmt.Printf("%d file(s) changed since %s; %d comment(s) inline, %d in margin\n",
		len(ctx.Files), short(ctx.HeadT, 12), len(ctx.Live), len(ctx.Margin))
	fmt.Printf("serving %s   (ctrl-c to stop)\n", url)

	if !opts.noOpen {
		b := browser.New("", os.Stdout, os.Stderr)
		go func() {
			time.Sleep(400 * time.Millisecond)
			b.Browse(url)
		}()
	}
	return http.Serve(ln, mux)
}

func handleComment(ctx *viewContext, gh *ghClient, r *http.Request) error {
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
	return postComment(gh, ctx.Repo, ctx.PR, ctx.HeadNow, d.Path, d.Line, d.Body)
}

func send(w http.ResponseWriter, code int, body, ctype string) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Security-Policy", cspHeader)
	w.WriteHeader(code)
	w.Write([]byte(body))
}

func sendJSON(w http.ResponseWriter, v map[string]any) {
	b, _ := json.Marshal(v)
	send(w, http.StatusOK, string(b), "application/json")
}
