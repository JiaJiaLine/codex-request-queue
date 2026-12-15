# Codex Request Queue

[简体中文](README.zh-CN.md) · [Download](https://github.com/JiaJiaLine/codex-request-queue/releases/latest) · [MIT](LICENSE)

A small, independent Go proxy for people running **Codex through CC Switch** or another local HTTP proxy. When several agents share a requests-per-minute budget, excess requests wait in FIFO order. Streaming responses pass through immediately.

```text
Codex  ──▶  127.0.0.1:15729  ──▶  127.0.0.1:15721  ──▶  provider
            shared queue           CC Switch
```

With the defaults, a burst of 20 requests sends 14 immediately and leaves 6 waiting until capacity opens up. The queue tracks a rolling 61 seconds. Tune both values for your provider.

## Quick start

1. Confirm your existing local proxy works with Codex. Check its port and save your original provider URL. This tool requires a trusted local HTTP upstream that accepts Bearer authentication and the Responses API over HTTP/SSE.
2. Download the archive for your system from [Releases](https://github.com/JiaJiaLine/codex-request-queue/releases/latest). Use **darwin** for macOS, **amd64** for Intel/AMD x64, and **arm64** for Apple Silicon or Windows/Linux on ARM64. Compare the archive's SHA-256 with `SHA256SUMS` using `shasum -a 256`, `sha256sum` or PowerShell's `Get-FileHash`. Binaries are unsigned. You can also build from source below.
3. Extract the archive, open a terminal in the extracted folder and run the command for your system. Leave this terminal open.

**macOS / Linux**

```sh
./codex-request-queue -upstream-port 15721 -limit 14 -window 61s
```

**Windows PowerShell**

```powershell
.\codex-request-queue.exe -upstream-port 15721 -limit 14 -window 61s
```

4. In another terminal, run `curl http://127.0.0.1:15729/healthz` (PowerShell users can use `curl.exe`). Check that `cc_switch_reachable` is true. This checks TCP connectivity only.
5. In your **existing active provider** under `~/.codex/config.toml`, replace just the local `base_url` line with the line below. Keep credentials unchanged. Leave CC Switch pointing to its existing provider to avoid a loop.

```toml
base_url = "http://127.0.0.1:15729/v1"
```

6. Fully restart Codex and any CLI sessions. Send a short message and check that `forwarded_total` increases. If it stays flat, check the active provider URL again. Switching providers or reapplying CC Switch settings may overwrite it.

**Undo** by restoring the old URL, restarting the clients and then pressing Ctrl+C in the proxy terminal. The program makes no configuration changes and installs no background service.

## Settings and limits

| Flag | Default | Meaning |
| --- | --- | --- |
| `-port` | 15729 | Local listener on 127.0.0.1 |
| `-upstream-port` | 15721 | Local HTTP proxy on 127.0.0.1 |
| `-limit` | 14 | Shared number of request starts per window |
| `-window` | 61s | Rolling window, e.g. 30s or 2m |

- Each process keeps its own in-memory counters. `queued` shows current waiters, `waited_total` counts waits and `upstream_429` counts 429 responses. A restart resets these counters.
- A 429 goes back to the caller. Later admissions pause for at least one window, extended by a longer Retry-After value (capped at 24 hours). The queue does not replay the failed request. Long waits can exceed client timeouts.
- It cannot increase quotas, coordinate other devices, fix token or billing limits, or see retries inside the upstream. WebSockets are unsupported. Use a provider configured for HTTP streaming.
- This proxy handles credentials and message content in memory. It forwards the Bearer header, uses no telemetry and logs no payloads. The listener accepts local clients without validating the token. Use only on trusted machines with a trusted upstream. Keep the listener and upstream ports distinct.

## Build and test

Go 1.24+ with the standard library. Run these commands from a source checkout.

```sh
go test ./...
go build -trimpath .
```

Tests use local mock servers. The release workflow runs race detection, then builds six archives from version tags. This community project is unaffiliated with OpenAI and CC Switch.
