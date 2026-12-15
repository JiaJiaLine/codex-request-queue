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

func TestRetryAfterDateBound(t *testing.T) {
	g := &gate{span: time.Second}
	start := time.Now()
	future := start.Add(72 * time.Hour).UTC().Format(http.TimeFormat)
	g.feedback(&http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{future}}})
	if g.resume.Before(start.Add(24*time.Hour)) || g.resume.After(time.Now().Add(24*time.Hour)) {
		t.Fatal("unbounded retry date")
	}
}

func TestAdaptivePacing(t *testing.T) {
	g := &gate{limit: 12, span: 65 * time.Second}
	at := time.Now()
	g.times = []time.Time{at}
	if delay := g.next().Sub(at); delay != 5416666667*time.Nanosecond {
		t.Fatalf("initial spacing: %v", delay)
	}
	for _, want := range []int{10, 8, 6, 6} {
		g.feedback(&http.Response{StatusCode: 429})
		if g.effective() != want {
			t.Fatalf("effective limit is %d, expected %d", g.effective(), want)
		}
	}
	success := &http.Response{StatusCode: 200}
	g.feedback(success)
	if g.successes != 0 {
		t.Fatal("counted an in-flight response during cooldown")
	}
	g.resume = time.Time{}
	for i := 1; i <= 84; i++ {
		g.feedback(success)
		if g.effective() != min(12, 6+i/12) {
			t.Fatalf("wrong recovery at response %d", i)
		}
	}
}
