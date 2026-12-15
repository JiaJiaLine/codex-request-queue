package main

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestSlidingWindow(t *testing.T) {
	g := &gate{limit: 2, span: 100 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	for i := 0; i < 3; i++ {
		if !g.take(ctx) {
			t.Fatal("request timed out")
		}
	}
	if time.Since(started) < g.span || g.sent != 3 {
		t.Fatal("limit exceeded")
	}
}
func TestCooldown(t *testing.T) {
	for _, tc := range []struct {
		status int
		retry  string
		wait   time.Duration
	}{
		{429, "", time.Second}, {429, "2", 2 * time.Second}, {429, "invalid", time.Second}, {200, "2", 0},
	} {
		g := &gate{limit: 5, span: time.Second}
		at := time.Now()
		g.feedback(&http.Response{StatusCode: tc.status, Header: http.Header{"Retry-After": []string{tc.retry}}})
		if tc.wait == 0 {
			if !g.resume.IsZero() || g.limited != 0 {
				t.Fatal("successful response triggered cooldown")
			}
		} else if g.resume.Before(at.Add(tc.wait)) || g.limited != 1 {
			t.Errorf("cooldown too short for %v", tc)
		}
	}
}
