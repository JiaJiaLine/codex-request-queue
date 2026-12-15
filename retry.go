package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
)

const maxReplayBody = 16 << 20
const maxErrorBody = 64 << 10

type retryTransport struct {
	base http.RoundTripper
	gate *gate
}

type joinedBody struct {
	io.Reader
	io.Closer
}

// On overflow preserve the prefix and stream the rest exactly once.
func capture(body io.ReadCloser, limit int64) ([]byte, io.ReadCloser, bool) {
	if body == nil || body == http.NoBody {
		return nil, http.NoBody, true
	}
	b, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, joinedBody{io.MultiReader(bytes.NewReader(b), body), body}, false
	}
	body.Close()
	return b, io.NopCloser(bytes.NewReader(b)), true
}

func temporary(r *http.Response) bool {
	if r.ContentLength > maxErrorBody || r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity" {
		return false
	}
	data, body, ok := capture(r.Body, maxErrorBody)
	r.Body = body
	if !ok {
		return false
	}
	message := strings.ToLower(string(data))
	for _, mark := range []string{"insufficient_quota", "billing_hard_limit", "billing_not_active", "insufficient balance", "insufficient user quota", "exceeded your current quota", "credit balance is too low", "额度不足", "余额不足"} {
		if strings.Contains(message, mark) {
			return false
		}
	}
	return true
}

// Retry before ReverseProxy sees any response headers. An established stream,
// a transport failure or an ambiguous write is never replayed by this loop.
func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	g := t.gate
	ctx := req.Context()
	replay := g.maxRetries > 0 && req.Method == http.MethodPost && req.URL.Path == "/v1/responses" && req.ContentLength <= maxReplayBody && len(req.Trailer) == 0
	var data []byte
	body := req.Body
	if replay {
		data, body, replay = capture(body, maxReplayBody)
	}
	for attempt := 0; ; attempt++ {
		if !g.take(ctx) {
			if body != nil {
				body.Close()
			}
			return nil, ctx.Err()
		}
		out := req.Clone(ctx)
		out.Body = body
		out.GetBody = nil
		if attempt > 0 {
			g.Lock()
			g.retries++
			g.Unlock()
		}
		resp, err := t.base.RoundTrip(out)
		if err != nil {
			return nil, err
		}
		g.feedback(resp)
		if resp.StatusCode != http.StatusTooManyRequests {
			if attempt > 0 && resp.StatusCode >= 200 && resp.StatusCode < 300 {
				g.Lock()
				g.recovered++
				g.Unlock()
			}
			return resp, nil
		}
		if !replay || attempt >= g.maxRetries || ctx.Err() != nil || !temporary(resp) {
			return resp, nil
		}
		resp.Body.Close()
		body = http.NoBody
		if len(data) > 0 {
			body = io.NopCloser(bytes.NewReader(data))
		}
	}
}
