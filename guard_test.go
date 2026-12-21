package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const configText = `model_provider = "custom"
model = "example"
[model_providers.another]
base_url = "http://127.0.0.1:15721/v1"
[model_providers.custom]
wire_api = "responses"
experimental_bearer_token = "PROXY_MANAGED"
base_url = 'http://127.0.0.1:15721/v1' # preserve
`

func TestScope(t *testing.T) {
	c := configGuard{upstream: "127.0.0.1:15721", queue: "127.0.0.1:15729"}
	for _, text := range []string{configText, strings.ReplaceAll(configText, "\n", "\r\n")} {
		out, state := c.plan([]byte(text))
		if state != "pending" || string(out) != strings.Replace(text, "15721/v1'", "15729/v1'", 1) {
			t.Fatalf("wrong scoped edit: %s", state)
		}
		if out, state = c.plan(out); out != nil || state != "routed" {
			t.Fatal("repeated write")
		}
	}
	for _, text := range []string{
		strings.Replace(configText, "PROXY_MANAGED", "different", 1),
		strings.Replace(configText, "custom", "another", 1),
		strings.ReplaceAll(configText, "15721", "19999"),
		strings.ReplaceAll(configText, "http://127.0.0.1:15721", "https://example.org"),
		strings.Replace(configText, "responses", "other", 1), configText + "invalid = [", "",
	} {
		if next, _ := c.plan([]byte(text)); next != nil {
			t.Fatal("unsafe edit")
		}
	}
}

func TestGuardAndPause(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c := configGuard{path: filepath.Join(t.TempDir(), "config.toml"), upstream: ln.Addr().String(), queue: "127.0.0.1:15729"}
	raw := []byte(strings.ReplaceAll(configText, "127.0.0.1:15721", c.upstream))
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(c.path, raw)
	info, _ := os.Stat(c.path)
	next, _ := c.plan(raw)
	write(c.path, append([]byte("# changed\n"), raw...))
	if c.replace(info, raw, next) != "changed" {
		t.Fatal("overwrote concurrent change")
	}
	write(c.path, raw)
	write(c.path+".queue-paused", nil)
	if c.check() != "paused" {
		t.Fatal("ignored pause")
	}
	if err := os.Remove(c.path + ".queue-paused"); err != nil {
		t.Fatal(err)
	}
	if c.check() != "restored" || c.check() != "routed" {
		t.Fatal("did not restore")
	}
	write(c.path, raw)
	ln.Close()
	if c.check() != "upstream_offline" {
		t.Fatal("rewrote an offline upstream")
	}
	link := c.path + ".link"
	if os.Symlink(c.path, link) == nil {
		c.path = link
		if c.check() != "unavailable" {
			t.Fatal("followed link")
		}
	}
}
