// Local-only Codex request queue. Request content is never logged.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const capacity = 12
const period = 65 * time.Second

type gate struct {
	sync.Mutex
	guardState, lastRepair         string
	guardRepairs                   int
	times                          []time.Time
	pending                        []chan struct{}
	limit                          int
	span                           time.Duration
	resume                         time.Time
	sent, limited, waited          int
	maxRetries, retries, recovered int
	penalty, successes             int
}

func (g *gate) trim(now time.Time) {
	for len(g.times) > 0 && !g.times[0].Add(g.span).After(now) {
		g.times = g.times[1:]
	}
}

func (g *gate) remove(ch chan struct{}) {
	for j, v := range g.pending {
		if v == ch {
			g.pending = append(g.pending[:j], g.pending[j+1:]...)
			if j == 0 && len(g.pending) > 0 {
				close(g.pending[0])
			}
			return
		}
	}
}

// Call these helpers with the gate locked. Round spacing up to avoid
// admitting an extra request at a fractional window boundary.
func (g *gate) effective() int { return g.limit - g.penalty }

func (g *gate) interval() time.Duration {
	return 1 + (g.span-1)/time.Duration(g.effective())
}

func (g *gate) next() time.Time {
	next := g.resume
	if n := len(g.times); n > 0 {
		if spaced := g.times[n-1].Add(g.interval()); spaced.After(next) {
			next = spaced
		}
		if n >= g.effective() {
			if release := g.times[n-g.effective()].Add(g.span); release.After(next) {
				next = release
			}
		}
	}
	return next
}

// Only the head waiter has a closed channel. It rechecks the sliding
// window and upstream cooldown before admitting one request.
func (g *gate) take(ctx context.Context) bool {
	ch := make(chan struct{})
	g.Lock()
	g.trim(time.Now())
	if len(g.pending) > 0 || time.Now().Before(g.next()) {
		g.waited++
	}
	if len(g.pending) == 0 {
		close(ch)
	}
	g.pending = append(g.pending, ch)
	g.Unlock()
	defer func() { g.Lock(); g.remove(ch); g.Unlock() }()
	select {
	case <-ctx.Done():
		return false
	case <-ch:
	}
	for {
		g.Lock()
		if ctx.Err() != nil {
			g.Unlock()
			return false
		}
		now := time.Now()
		g.trim(now)
		next := g.next()
		if !next.After(now) {
			g.times = append(g.times, now)
			g.sent++
			g.Unlock()
			return true
		}
		g.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-time.After(time.Until(next)):
		}
	}
}

func (g *gate) feedback(r *http.Response) error {
	g.Lock()
	defer g.Unlock()
	if r.StatusCode >= 200 && r.StatusCode < 300 {
		if g.penalty > 0 && !time.Now().Before(g.resume) {
			g.successes++
			if g.successes >= 12 {
				g.penalty--
				g.successes = 0
			}
		}
	} else {
		g.successes = 0
	}
	if r.StatusCode == 429 {
		g.penalty = min(g.penalty+2, g.limit/2)
		g.limited++
		now := time.Now()
		until := now.Add(g.span)
		raw := r.Header.Get("Retry-After")
		if d, e := http.ParseTime(raw); e == nil && d.After(until) {
			// Cap both forms of Retry-After at a day, without shortening the configured window.
			if capAt := now.Add(24 * time.Hour); d.After(capAt) {
				d = capAt
			}
			if d.After(until) {
				until = d
			}
		}
		if n, e := strconv.Atoi(raw); e == nil && n > 0 {
			d := now.Add(time.Duration(min(n, 86400)) * time.Second)
			if d.After(until) {
				until = d
			}
		}
		if until.After(g.resume) {
			g.resume = until
		}
	}
	return nil
}

func (g *gate) status(w http.ResponseWriter, upstream string) {
	conn, err := net.DialTimeout("tcp4", upstream, time.Second)
	if err == nil {
		conn.Close()
	}
	g.Lock()
	g.trim(time.Now())
	data := map[string]any{
		"service":             "codex-request-queue",
		"version":             "0.3.0",
		"guard_state":         g.guardState,
		"guard_repairs":       g.guardRepairs,
		"last_guard_repair":   g.lastRepair,
		"effective_limit":     g.effective(),
		"interval_seconds":    g.interval().Seconds(),
		"max_retries":         g.maxRetries,
		"retries_total":       g.retries,
		"recovered_total":     g.recovered,
		"cc_switch_reachable": err == nil,
		"limit":               g.limit,
		"window_seconds":      g.span.Seconds(),
		"queued":              len(g.pending),
		"in_window":           len(g.times),
		"forwarded_total":     g.sent,
		"waited_total":        g.waited,
		"upstream_429":        g.limited,
		"cooldown_seconds":    max(0, int(math.Ceil(time.Until(g.resume).Seconds()))),
	}
	g.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(data)
}

func proxy(g *gate, upstream, host string) http.Handler {
	dest := &url.URL{Scheme: "http", Host: upstream}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableCompression = true
	transport.DialContext = (&net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	p := httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.SetURL(dest); r.Out.Host = upstream },
		Transport: &retryTransport{base: transport, gate: g}, FlushInterval: -1, ErrorLog: log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) {
			http.Error(w, "Local queue: local upstream unavailable", 502)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.URL.IsAbs() || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Upgrade") != "" {
			http.Error(w, "Forbidden", 403)
			return
		}
		if r.URL.Path == "/healthz" && r.Method == "GET" {
			g.status(w, upstream)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/v1/") || strings.Contains(r.URL.Path, "..") || (r.Method != "GET" && r.Method != "POST" && r.Method != "DELETE") {
			http.NotFound(w, r)
			return
		}
		if auth := r.Header.Get("Authorization"); !strings.HasPrefix(auth, "Bearer ") || strings.TrimSpace(auth[7:]) == "" {
			http.Error(w, "Missing authorization", 401)
			return
		}
		p.ServeHTTP(w, r)
	})
}

func main() {
	port := flag.Int("port", 15729, "local listening port on 127.0.0.1")
	upstream := flag.Int("upstream-port", 15721, "local provider proxy port on 127.0.0.1")
	limit := flag.Int("limit", capacity, "requests allowed per sliding window")
	span := flag.Duration("window", period, "sliding window duration, e.g. 65s or 2m")
	retries := flag.Int("retries", 2, "extra attempts for temporary HTTP 429 responses (0–5)")
	guardPath := flag.String("guard-config", "", "opt in to repairing the CC Switch URL in this Codex config.toml")
	flag.Parse()
	if flag.NArg() != 0 || *retries < 0 || *retries > 5 || *port < 1 || *port > 65535 || *upstream < 1 || *upstream > 65535 || *port == *upstream || *limit < 1 || *span <= 0 {
		fmt.Fprintln(os.Stderr, "Choose distinct ports (1–65535), a positive limit and window, and 0–5 retries.")
		os.Exit(2)
	}
	local := "127.0.0.1:" + strconv.Itoa(*port)
	target := "127.0.0.1:" + strconv.Itoa(*upstream)
	g := &gate{guardState: "off", limit: *limit, span: *span, maxRetries: *retries}
	server := http.Server{Addr: local, Handler: proxy(g, target, local), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	ln, err := net.Listen("tcp4", local)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *guardPath != "" {
		g.guardState = "starting"
		go (configGuard{path: *guardPath, upstream: target, queue: local}).watch(g)
	}
	fmt.Printf("http://%s/v1 -> http://%s/v1 | %d requests per %s\nStatus: http://%s/healthz\n", local, target, *limit, *span, local)
	if err := server.Serve(ln); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
