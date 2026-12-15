package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const retryHost = "127.0.0.1:18080"
const retryPayload = `{"input":"hello","stream":true}`

func retryRequest(method string) *http.Request {
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader(retryPayload)
	}
	req := httptest.NewRequest(method, "/v1/responses", body)
	req.Host = retryHost
	req.Header.Set("Authorization", "Bearer simulated")
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestRetryPolicy(t *testing.T) {
	const window = 30 * time.Millisecond
	for _, tc := range []struct {
		name, method string
		retries      int
		codes        []int
	}{
		{"success", "POST", 2, []int{429, 200}},
		{"exhausted", "POST", 2, []int{429, 429, 429}},
		{"disabled", "POST", 0, []int{429}},
		{"read", "GET", 2, []int{429}},
		{"delete", "DELETE", 2, []int{429}},
		{"server failure", "POST", 2, []int{503}},
		{"server failure after retry", "POST", 2, []int{429, 502}},
		{"error in started stream", "POST", 2, []int{200}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			events := make(chan time.Time, len(tc.codes))
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := int(calls.Add(1))
				if n > len(tc.codes) {
					t.Errorf("unexpected request %d", n)
					w.WriteHeader(500)
					return
				}
				events <- time.Now()
				b, err := io.ReadAll(r.Body)
				if err != nil || r.Method != tc.method || r.URL.Path != "/v1/responses" ||
					r.Header.Get("Authorization") != "Bearer simulated" || (r.Method == "POST" && string(b) != retryPayload) {
					t.Errorf("request %d changed in transit", n)
				}
				code := tc.codes[n-1]
				if code == 200 {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "data: first\n\n")
					w.(http.Flusher).Flush()
					if n == 1 {
						io.WriteString(w, "data: {\"error\":429}\n\n")
					}
					return
				}
				w.WriteHeader(code)
				fmt.Fprintf(w, `{"attempt":%d}`, n)
			}))
			defer upstream.Close()
			handler := proxy(&gate{limit: 12, span: window, maxRetries: tc.retries}, upstream.Listener.Addr().String(), retryHost)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, retryRequest(tc.method).WithContext(ctx))
			want := len(tc.codes)
			if int(calls.Load()) != want {
				t.Fatalf("got %d attempts, want %d", calls.Load(), want)
			}
			prev := <-events
			for i := 1; i < want; i++ {
				next := <-events
				if next.Sub(prev) < window {
					t.Errorf("attempt %d after %s, expected at least %s", i+1, next.Sub(prev), window)
				}
				prev = next
			}
			last := tc.codes[want-1]
			expected := fmt.Sprintf(`{"attempt":%d}`, want)
			if last == 200 {
				expected = "data: first\n\n"
				if want == 1 {
					expected += "data: {\"error\":429}\n\n"
				}
			}
			if w.Code != last || w.Body.String() != expected {
				t.Fatalf("got %d %q, want %d %q", w.Code, w.Body.String(), last, expected)
			}
		})
	}
}

func TestCancelDuringRetryCooldown(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	handler := proxy(&gate{limit: 12, span: time.Minute, maxRetries: 2}, upstream.Listener.Addr().String(), retryHost)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), retryRequest("POST").WithContext(ctx))
	}()
	// Synchronize on the proxy's public status so the first 429 has actually arrived.
	deadline := time.After(3 * time.Second)
	for {
		select {
		case <-done:
			t.Fatal("proxy returned before cancellation")
		case <-deadline:
			t.Fatal("proxy did not observe the first 429")
		case <-time.After(5 * time.Millisecond):
		}
		check := httptest.NewRequest("GET", "/healthz", nil)
		check.Host = retryHost
		status := httptest.NewRecorder()
		handler.ServeHTTP(status, check)
		var info struct {
			Limited int `json:"upstream_429"`
		}
		if err := json.Unmarshal(status.Body.Bytes(), &info); err != nil {
			t.Fatal(err)
		}
		if info.Limited == 1 {
			break
		}
	}
	cancel()
	select {
	case <-done:
		if calls.Load() != 1 {
			t.Fatalf("got %d attempts, want 1", calls.Load())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("client cancellation did not stop the retry")
	}
}

func TestDoNotRetryPermanentOrUnrelated429(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"/v1/responses", `{"error":{"code":"insufficient_quota"}}`},
		{"/v1/responses", `{"error":{"message":"余额不足"}}`},
		{"/v1/files", `{"error":"rate limited"}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusTooManyRequests)
				io.WriteString(w, tc.body)
			}))
			defer upstream.Close()
			handler := proxy(&gate{limit: 12, span: 30 * time.Millisecond, maxRetries: 2}, upstream.Listener.Addr().String(), retryHost)
			r := retryRequest("POST")
			r.URL.Path = tc.path
			r.RequestURI = tc.path
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if calls.Load() != 1 || w.Code != 429 || w.Body.String() != tc.body {
				t.Fatalf("got %d attempts, response %d %q", calls.Load(), w.Code, w.Body.String())
			}
		})
	}
}

func TestReplayBufferLimit(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  bool
	}{{"1234", true}, {"12345", false}} {
		_, body, ok := capture(io.NopCloser(strings.NewReader(tc.input)), 4)
		b, err := io.ReadAll(body)
		body.Close()
		if err != nil || ok != tc.want || string(b) != tc.input {
			t.Fatal("buffer limit changed request contents")
		}
	}
}
