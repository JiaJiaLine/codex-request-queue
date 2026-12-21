package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const maxConfigBytes = 2 << 20

type configGuard struct {
	path, upstream, queue string
}

func (c configGuard) paused() bool {
	_, err := os.Lstat(c.path + ".queue-paused")
	return !os.IsNotExist(err)
}

// Check the parsed document twice. This permits a one-value edit without
// reserializing unrelated settings, comments, or other providers.
func (c configGuard) plan(raw []byte) ([]byte, string) {
	var doc map[string]any
	if toml.Unmarshal(raw, &doc) != nil {
		return nil, "invalid_config"
	}
	providers, _ := doc["model_providers"].(map[string]any)
	p, _ := providers["custom"].(map[string]any)
	if doc["model_provider"] != "custom" || p["experimental_bearer_token"] != "PROXY_MANAGED" || p["wire_api"] != "responses" {
		return nil, "unmanaged"
	}
	src := "http://" + c.upstream + "/v1"
	dst := "http://" + c.queue + "/v1"
	if p["base_url"] == dst {
		return nil, "routed"
	}
	if p["base_url"] != src {
		return nil, "unmanaged"
	}
	p["base_url"] = dst
	re := regexp.MustCompile(`(?m)^[ \t]*base_url[ \t]*=[ \t]*["'](` + regexp.QuoteMeta(src) + `)["'][ \t]*(?:#[^\n]*)?\r?$`)
	matches := re.FindAllSubmatchIndex(raw, 17)
	if len(matches) > 16 {
		return nil, "ambiguous"
	}
	for _, m := range matches {
		out := make([]byte, 0, len(raw)+len(dst))
		out = append(out, raw[:m[2]]...)
		out = append(out, dst...)
		out = append(out, raw[m[3]:]...)
		var check map[string]any
		if toml.Unmarshal(out, &check) == nil && reflect.DeepEqual(doc, check) {
			return out, "pending"
		}
	}
	return nil, "ambiguous"
}

func (c configGuard) replace(info os.FileInfo, raw, next []byte) string {
	tmp, err := os.CreateTemp(filepath.Dir(c.path), ".queue-*.tmp")
	if err != nil {
		return "write_error"
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(next)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err != nil || closeErr != nil {
		return "write_error"
	}
	// CC Switch and Codex can both save while a check is running.
	latest, err := os.Lstat(c.path)
	if err != nil || !latest.Mode().IsRegular() || !os.SameFile(info, latest) || latest.Size() != int64(len(raw)) {
		return "changed"
	}
	current, err := os.ReadFile(c.path)
	if err != nil || !bytes.Equal(raw, current) {
		return "changed"
	}
	if c.paused() {
		return "paused"
	}
	if os.Rename(tmp.Name(), c.path) != nil {
		return "write_error"
	}
	return "restored"
}

func (c configGuard) check() string {
	if c.paused() {
		return "paused"
	}
	info, err := os.Lstat(c.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigBytes {
		return "unavailable"
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return "unavailable"
	}
	next, state := c.plan(raw)
	if next == nil {
		return state
	}
	if time.Since(info.ModTime()) < time.Second {
		return "pending"
	}
	conn, err := net.DialTimeout("tcp4", c.upstream, 500*time.Millisecond)
	if err != nil {
		return "upstream_offline"
	}
	conn.Close()
	return c.replace(info, raw, next)
}

func (c configGuard) watch(g *gate) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		state := c.check()
		g.Lock()
		if state == "restored" {
			g.guardRepairs++
			g.lastRepair = time.Now().UTC().Format(time.RFC3339)
			state = "routed"
		}
		g.guardState = state
		g.Unlock()
		<-ticker.C
	}
}
