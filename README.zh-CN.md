# Codex Request Queue

[English](README.md) · [下载程序](https://github.com/JiaJiaLine/codex-request-queue/releases/latest) · [MIT 许可证](LICENSE)

多个 Codex 会话或子代理共用请求额度时，短时间内发出大量请求可能触发 HTTP 429。这个小工具会按先后顺序间隔发出请求，同时保留流式输出。适用于已经通过 CC Switch 或其他本机 HTTP 代理使用 Codex 的用户。

```text
Codex  ──▶  本机排队服务  ──▶  CC Switch  ──▶  模型服务商
              15729            15721
```

**v0.3.0** 默认在滚动的 65 秒内均匀放行最多 12 个请求。假设队列空闲时同时收到 3 个请求，第一个立即发出，第二个约在 5.42 秒后发出，第三个约在 10.83 秒后发出。请根据服务商的实际额度调整参数。

## 快速开始

1. 确认 Codex 已能通过本机代理使用模型，记下原来的地址和端口。上游需要支持 Bearer 鉴权和 HTTP 流式 Responses API。
2. 在[下载页](https://github.com/JiaJiaLine/codex-request-queue/releases/latest)选择压缩包。搭载苹果芯片的 Mac 选 `darwin-arm64`，Intel Mac 选 `darwin-amd64`。Windows 和 Linux 用户选择对应系统，普通 Intel 或 AMD 电脑选 `amd64`，ARM 电脑选 `arm64`。
3. 用 macOS 的 `shasum -a 256 文件名`、Linux 的 `sha256sum 文件名` 或 PowerShell 的 `Get-FileHash 文件名` 核对下载页的 `SHA256SUMS`。预编译程序未经签名，也可以自行编译。
4. 解压后，在程序所在目录打开终端，按系统运行下面的命令。把 15721 换成你的本机代理端口。保持这个终端运行。

**macOS 和 Linux**

```sh
./codex-request-queue -upstream-port 15721 -limit 12 -window 65s -retries 2
```

**Windows PowerShell**

```powershell
.\codex-request-queue.exe -upstream-port 15721 -limit 12 -window 65s -retries 2
```

5. 另开一个终端，运行 `curl http://127.0.0.1:15729/healthz`。Windows 可用 `curl.exe`。确认 `cc_switch_reachable` 为 `true`，表示本机上游端口可连接。
6. 备份用户目录中的 `.codex/config.toml`。在当前使用的模型供应商配置中只替换原来的本机地址，保留鉴权配置。CC Switch 中的远程地址保持原样，避免形成转发循环。

```toml
base_url = "http://127.0.0.1:15729/v1"
```

7. 完全退出并重开 Codex 和已有的 CLI 会话。发送一条短消息，再查一次健康接口。**看到 `forwarded_total` 增加，才能确认请求经过队列。** 如果没有增加，请核对当前供应商和地址。切换供应商或重新应用 CC Switch 配置可能覆盖地址。

## 可选的 CC Switch 配置守护

**默认关闭。** 如果 CC Switch 重启后会把地址改回直连，可先备份配置并停止旧版排队服务，再用以下命令启动。请保持终端运行。程序不会自行安装后台服务。

```sh
# macOS / Linux
./codex-request-queue -guard-config "$HOME/.codex/config.toml"
```

```powershell
# Windows PowerShell
.\codex-request-queue.exe -guard-config "$HOME\.codex\config.toml"
```

- 每 2 秒检查一次指定文件。仅当当前供应商为 `custom`、接口为 `responses`、CC Switch 已设置 `PROXY_MANAGED` 占位标记且上游端口可连接时，才会把对应的本机直连地址改回队列地址。不要手工添加占位标记。地址需要是单行的 `base_url`，格式见上文。
- 只修改这个地址，保留其他字段和注释。遇到符号链接、超过 2 MiB 的文件、无效配置或未识别的格式会跳过。文件写入后至少等一秒再修复，替换前重新核对内容。避免与其他程序同时编辑。
- 在 `/healthz` 查看 `guard_state`、`guard_repairs`、`last_guard_repair`。状态为 `routed` 表示文件里的地址已指向队列。若旧会话仍在直连，重启客户端并通过 `forwarded_total` 核实。
- **暂停并恢复直连**时，在配置文件旁创建空文件 `config.toml.queue-paused`，等状态变为 `paused`，再把地址改回上游并重启客户端。该标记在重启后依然有效。要重新启用守护，移除这个空文件。也可以不带 `-guard-config` 重启程序来关闭守护。
- **卸载**时先暂停守护，恢复原地址并重启客户端，最后按 Ctrl+C 停止排队服务。进程退出不会自动还原配置。

## 启动参数

| 启动参数 | 默认值 | 作用 |
| --- | --- | --- |
| `-port` | 15729 | 在 127.0.0.1 上监听的本机端口 |
| `-upstream-port` | 15721 | CC Switch 等本机代理的 HTTP 端口，需和监听端口不同 |
| `-limit` | 12 | 每个窗口最多发出多少次请求，含重试 |
| `-window` | 65s | 滚动窗口时长，可填 30s、2m 等 |
| `-retries` | 2 | 单个请求额外重试的次数，填 0 可关闭，最高 5 次 |

## 遇到 429 时会怎样？

- **整个队列**暂停放行至少一个窗口。如果上游的 `Retry-After` 指定了更长的等待时间，就按它延长冷却，最多采纳 24 小时。
- 每收到一次 429，当前上限就减少 2，最低为配置值的一半，向上取整。按默认设置，上限会从 12 依次降到 10、8、6。每连续收到 12 个 2xx 响应，上限就恢复 1，直到回到配置值。
- **只有 `POST /v1/responses` 遇到限流 429 才会自动重试**。每次重试都会重新排到队尾，占用一次额度。取消请求会停止排队。客户端也可能在重试前就已超时。
- 为了重试，程序只在内存中保留每个请求最多 16 MiB 的正文。超过这个大小、明确的 `insufficient_quota` 或计费错误、网络故障、5xx 响应以及已开始的流式输出都不会重试。

## 查看 `/healthz` 状态

| 字段 | 含义 |
| --- | --- |
| `limit`、`window_seconds`、`max_retries` | 配置的请求上限、窗口秒数和重试次数上限 |
| `effective_limit`、`interval_seconds` | 当前请求上限和放行间隔秒数 |
| `queued`、`in_window`、`cooldown_seconds` | 正在排队的请求数、当前窗口内已发出的请求次数和剩余冷却秒数 |
| `forwarded_total`、`waited_total` | 累计转发次数和累计等待次数 |
| `upstream_429`、`retries_total`、`recovered_total` | 累计收到的上游 429 次数、自动重试次数和重试后收到 2xx 的请求数 |

每个进程单独在内存中计数，重启后清零。

## 适用范围与隐私

- 只有经过同一进程的请求才共享计数。其他设备、上游自己的重试、令牌用量限制和账户余额都可能导致 429。此工具无法提高服务商额度，也不支持 WebSocket。
- 数据在内存里转发，包括请求正文和鉴权头。程序没有遥测，不记录密钥或对话。它只监听本机地址，检查 Bearer 格式，实际凭据由上游验证。请只在可信设备上使用，并确认上游端口属于你信任的程序。

## 从源码运行

项目使用 [go-toml v2](https://github.com/pelletier/go-toml) 验证配置文件。安装 Go 1.24 或更高版本，在项目目录运行以下命令。自动化测试使用本机模拟服务。

```sh
go test ./...
go build -trimpath .
```

本项目使用 Go 标准库，由社区独立开发，与 OpenAI 和 CC Switch 没有官方关联。
