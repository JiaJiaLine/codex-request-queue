package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFIFOAndCancellation(t *testing.T) {
	// Hold the head until every waiter has joined, then cancel it to release the queue.
	g := &gate{limit: 1, span: 40 * time.Millisecond, resume: time.Now().Add(time.Minute)}
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	start := func(want int) (context.CancelFunc, <-chan bool) {
		t.Helper()
		worker, cancel := context.WithCancel(ctx)
		done := make(chan bool, 1)
		go func() { done <- g.take(worker) }()
		for {
			g.Lock()
			n := len(g.pending)
			g.Unlock()
			if n == want {
				return cancel, done
			}
			if ctx.Err() != nil {
				cancel()
				t.Fatalf("queue length = %d, want %d", n, want)
			}
			time.Sleep(time.Millisecond)
		}
	}
	cancelHead, head := start(1)
	_, first := start(2)
	cancelMiddle, middle := start(3)
	_, last := start(4)
	cancelMiddle()
	if <-middle {
		t.Fatal("cancelled middle request was admitted")
	}
	g.Lock()
	g.resume = time.Time{}
	g.Unlock()
	cancelHead()
	if <-head {
		t.Fatal("cancelled head was admitted")
	}
	select {
	case ok := <-first:
		if !ok {
			t.Fatal("first request timed out")
		}
	case <-last:
		t.Fatal("last request jumped the queue")
	}
	if !<-last {
		t.Fatal("last request timed out")
	}
	if g.sent != 2 || len(g.pending) != 0 {
		t.Fatalf("sent %d, pending %d", g.sent, len(g.pending))
	}
}

func TestStreamingRoundTrip(t *testing.T) {
	firstRead := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "{}" || r.RequestURI != "/v1/responses?stream=true" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("request changed in transit")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-firstRead:
			io.WriteString(w, "data: last\n\n")
		case <-r.Context().Done():
			t.Error("stream ended before first event reached client")
		}
	}))
	defer upstream.Close()
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = proxy(&gate{limit: 1, span: time.Second}, upstream.Listener.Addr().String(), server.Listener.Addr().String())
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/responses?stream=true", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	if line, err := reader.ReadString('\n'); err != nil || line != "data: first\n" {
		t.Fatalf("first event %q, error %v", line, err)
	}
	close(firstRead)
	if rest, err := io.ReadAll(reader); err != nil || string(rest) != "\ndata: last\n\n" {
		t.Fatalf("remaining stream %q, error %v", rest, err)
	}
}

func TestRejectUnexpectedHostAndOrigin(t *testing.T) {
	const host = "127.0.0.1:18080"
	g := &gate{limit: 2, span: time.Second}
	handler := proxy(g, "127.0.0.1:0", host)
	for _, tc := range []struct{ host, origin string }{{"example.invalid", ""}, {host, "https://example.invalid"}} {
		r := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		r.Host = tc.host
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", "Bearer test")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("host %q origin %q got %d", tc.host, tc.origin, w.Code)
		}
	}
	if g.sent != 0 {
		t.Error("rejected requests consumed quota")
	}
}
