# v0.2.0

**Automatic HTTP 429 retries and smoother pacing**

- The queue now spaces attempts about 5.42 seconds apart by default, with a maximum of 12 in 65 seconds.
- A 429 lowers the limit and pauses the queue. Eligible Responses API requests can try again twice. Set `-retries 0` to disable replay.
- The status endpoint reports the current limit, retry attempts and recoveries. The original counters reset at restart.
- If you passed `-limit 14 -window 61s` explicitly, remove those flags to use the new defaults. Leave time for cooldowns in your client timeout.

**自动重试与均匀放行**

- 默认每 65 秒最多放行 12 次，相邻请求间隔约 5.42 秒。遇到 429 后先降速、冷却，再为符合条件的请求最多重试 2 次。
- 通过 `/healthz` 查看当前限速、重试次数与恢复数量。重启程序会清零计数。
- 若旧启动命令里写了 `-limit 14 -window 61s`，请移除这两项以使用新版默认值。客户端超时仍可能提前结束等待。

For macOS choose darwin, for Intel/AMD x64 choose amd64, and for Apple Silicon choose darwin-arm64. Windows and Linux builds are also available. These community builds are unsigned. Check SHA256SUMS before use.
