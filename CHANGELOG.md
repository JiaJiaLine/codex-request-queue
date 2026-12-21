# v0.3.0

**Optional CC Switch configuration guard**

- Opt in with `-guard-config` followed by the path to your Codex config. The public build leaves the guard off by default.
- Restore only the managed local provider URL after CC Switch resets it. Check `guard_state`, `guard_repairs` and `last_guard_repair` at `/healthz`.
- Create `config.toml.queue-paused` next to the config to pause repairs across restarts. Back up your settings before opting in. Restart clients that still use the previous address.
- Existing pacing and bounded retry defaults are unchanged. Archives include setup instructions in English and Chinese.

**可选的 CC Switch 配置守护**

- 公开版默认关闭守护。先备份配置，再用 `-guard-config` 指定 Codex 配置文件。只恢复符合条件的本机托管地址。
- 在配置旁创建 `config.toml.queue-paused` 可暂停守护，重启后继续有效。通过 `/healthz` 查看恢复次数和时间。旧会话可能需要重启。
- 延续上一版的均匀放行和自动重试。压缩包内附中英文说明。

For macOS choose darwin, for Intel/AMD x64 choose amd64, and for Apple Silicon choose darwin-arm64. Windows and Linux builds are also available. Community builds are unsigned. Check SHA256SUMS before use.
