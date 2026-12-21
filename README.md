# Codex Request Queue

[简体中文](README.zh-CN.md) · [Download](https://github.com/JiaJiaLine/codex-request-queue/releases/latest) · [MIT](LICENSE)

A small, independent Go proxy for people running **Codex through CC Switch** or another local HTTP proxy. It spaces out requests from multiple agents in the order they arrive. Streaming responses pass through immediately.

```text
Codex  ──▶  127.0.0.1:15729  ──▶  127.0.0.1:15721  ──▶  provider
            shared queue           CC Switch
```

**v0.3.0** spreads 12 requests over a rolling 65-second window by default. If three requests arrive together at an idle queue, the first starts immediately, the second after about 5.42 seconds and the third after 10.83 seconds. Tune the rate to your provider’s limits.

## Quick start

1. Confirm your existing local proxy works with Codex. Check its port and save your original provider URL. This tool requires a trusted local HTTP upstream that accepts Bearer authentication and the Responses API over HTTP/SSE.
2. Download the archive for your system from [Releases](https://github.com/JiaJiaLine/codex-request-queue/releases/latest). Use **darwin** for macOS, **amd64** for Intel/AMD x64, and **arm64** for Apple Silicon or Windows/Linux on ARM64. Compare the archive's SHA-256 with `SHA256SUMS` using `shasum -a 256`, `sha256sum` or PowerShell's `Get-FileHash`. Binaries are unsigned. You can also build from source below.
3. Extract the archive, open a terminal in the extracted folder and run the command for your system. Replace 15721 with your local proxy’s port and leave this terminal open.

**macOS / Linux**

```sh
./codex-request-queue -upstream-port 15721 -limit 12 -window 65s -retries 2
```

**Windows PowerShell**

```powershell
.\codex-request-queue.exe -upstream-port 15721 -limit 12 -window 65s -retries 2
```

4. In another terminal, run `curl http://127.0.0.1:15729/healthz` (PowerShell users can use `curl.exe`). Check that `cc_switch_reachable` is true. This checks TCP connectivity only.
5. Back up `~/.codex/config.toml`. In the **active provider** section, replace just the local `base_url` line with the line below. Keep credentials unchanged. Leave CC Switch pointing to its existing provider to avoid a loop.

```toml
base_url = "http://127.0.0.1:15729/v1"
```

6. Fully restart Codex and any CLI sessions. Send a short message and check that `forwarded_total` increases. If it stays flat, check the active provider URL again. Switching providers or reapplying CC Switch settings may overwrite it.

## Optional CC Switch configuration guard

**Off by default.** If CC Switch resets the URL on launch, back up the config and stop any existing queue before running one of these commands. Leave the terminal open. This program does not install a background service.

```sh
# macOS / Linux
./codex-request-queue -guard-config "$HOME/.codex/config.toml"
```

```powershell
# Windows PowerShell
.\codex-request-queue.exe -guard-config "$HOME\.codex\config.toml"
```

- Every two seconds the guard checks the specified file. It requires active provider `custom`, wire API `responses`, the `PROXY_MANAGED` bearer placeholder set by CC Switch, and a reachable local upstream. Do not add this placeholder yourself.
- Only the matching local upstream URL in a single-line `base_url` assignment is changed to the queue URL. Other fields and comments are preserved. The guard skips symlinks, files over 2 MiB, invalid TOML and unfamiliar formats. It waits at least one second after a write and checks the contents again before replacing the file. Avoid concurrent editing.
- Check `guard_state`, `guard_repairs` and `last_guard_repair` at `/healthz`. A state of `routed` confirms the file points at the queue. Restart clients holding old settings and verify actual traffic with `forwarded_total`.
- **Pause and switch to direct routing** by creating an empty `config.toml.queue-paused` next to the config. Wait for `paused`, restore the original URL and restart clients. The pause persists across restarts. Remove the marker to resume. Running without `-guard-config` also disables the guard.
- **Undo** by pausing the guard, restoring the original URL and restarting clients before pressing Ctrl+C in the queue terminal. Exiting does not restore the URL.

## Settings and limits

| Flag | Default | Meaning |
| --- | --- | --- |
| `-port` | 15729 | Local listener on 127.0.0.1 |
| `-upstream-port` | 15721 | Local HTTP proxy on 127.0.0.1 |
| `-limit` | 12 | Maximum request starts per window, including retries |
| `-window` | 65s | Rolling window, e.g. 30s or 2m |
| `-retries` | 2 | Extra attempts per eligible request, from 0 (off) to 5 |

## What happens after a 429?

- **The entire queue** pauses new requests for at least one window. A longer `Retry-After` extends the pause, with the header value capped at 24 hours.
- Each 429 lowers the current limit by 2, down to half the configured limit rounded up. With defaults, the limit falls from 12 to 10, then 8, then 6. Every 12 consecutive 2xx responses raise it by 1 up to the configured limit.
- **Only `POST /v1/responses`** can retry a rate-limit 429. Each retry joins the back of the queue and counts toward the same limit. Canceling the request stops the wait. Client timeouts can end it before a retry starts.
- The queue keeps up to 16 MiB of each request body in memory for retries. It skips retries for larger bodies, explicit `insufficient_quota` or billing errors, network failures, 5xx responses and streams that have already started.

## Reading `/healthz`

| Fields | Meaning |
| --- | --- |
| `limit`, `window_seconds`, `max_retries` | Configured limits |
| `effective_limit`, `interval_seconds` | Current limit and spacing between starts |
| `queued`, `in_window`, `cooldown_seconds` | Requests waiting, attempts in the current window and seconds left on pause |
| `forwarded_total`, `waited_total` | Total attempts forwarded and total waits |
| `upstream_429`, `retries_total`, `recovered_total` | Upstream 429s, retry attempts and requests that received a 2xx after retrying |

Each process keeps its own counters in memory. Restarting resets them.

## Scope and privacy

- The queue cannot increase quotas, coordinate other devices, fix token or billing limits, or see retries inside the upstream. WebSockets are unsupported. Use a provider configured for HTTP streaming.
- This proxy handles credentials and message content in memory. It forwards the Bearer header, uses no telemetry and logs no payloads. The listener accepts local clients without validating the token. Use only on trusted machines with a trusted upstream. Keep the listener and upstream ports distinct.

## Build and test

Go 1.24+ with [go-toml v2](https://github.com/pelletier/go-toml) for configuration validation. Run these commands from a source checkout.

```sh
go test ./...
go build -trimpath .
```

Tests use local mock servers. The release workflow runs race detection, then builds six archives from version tags. This community project is unaffiliated with OpenAI and CC Switch.
