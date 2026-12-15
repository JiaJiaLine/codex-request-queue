# Codex Request Queue

[English](README.md) · [下载程序](https://github.com/JiaJiaLine/codex-request-queue/releases/latest) · [MIT 许可证](LICENSE)

多个 Codex 会话或子代理共用请求额度时，短时间内发出大量请求可能触发 HTTP 429。这个小工具会让超出预算的请求按顺序等待，同时保留流式输出。适用于已经通过 CC Switch 或其他本机 HTTP 代理使用 Codex 的用户。

```text
Codex  ──▶  本机排队服务  ──▶  CC Switch  ──▶  模型服务商
              15729            15721
```

默认按滚动的 61 秒计算，最多放行 14 个请求。假设队列刚启动，同时来了 20 个请求，前 14 个立即发出，后 6 个等待最早的请求移出时间窗口。请根据实际额度调整参数。

## 快速开始

1. 确认 Codex 已能通过本机代理使用模型，记下原来的地址和端口。上游需要支持 Bearer 鉴权和 HTTP 流式 Responses API。
2. 在[下载页](https://github.com/JiaJiaLine/codex-request-queue/releases/latest)选择压缩包。搭载苹果芯片的 Mac 选 `darwin-arm64`，Intel Mac 选 `darwin-amd64`。Windows 和 Linux 用户选择对应系统，普通 Intel 或 AMD 电脑选 `amd64`，ARM 电脑选 `arm64`。
3. 用 macOS 的 `shasum -a 256 文件名`、Linux 的 `sha256sum 文件名` 或 PowerShell 的 `Get-FileHash 文件名` 核对下载页的 `SHA256SUMS`。预编译程序未经签名，也可以自行编译。
4. 解压后，在程序所在目录打开终端，按系统运行下面的命令。把 15721 换成你的本机代理端口。保持这个终端运行。

**macOS 和 Linux**

```sh
./codex-request-queue -upstream-port 15721 -limit 14 -window 61s
```

**Windows PowerShell**

```powershell
.\codex-request-queue.exe -upstream-port 15721 -limit 14 -window 61s
```

5. 另开一个终端，运行 `curl http://127.0.0.1:15729/healthz`。Windows 可用 `curl.exe`。确认 `cc_switch_reachable` 为 `true`，表示本机上游端口可连接。
6. 备份用户目录中的 `.codex/config.toml`。在当前使用的模型供应商配置中只替换原来的本机地址，保留鉴权配置。CC Switch 中的远程地址保持原样，避免形成转发循环。

```toml
base_url = "http://127.0.0.1:15729/v1"
```

7. 完全退出并重开 Codex 和已有的 CLI 会话。发送一条短消息，再查一次健康接口。**看到 `forwarded_total` 增加，才能确认请求经过队列。** 如果没有增加，请核对当前供应商和地址。切换供应商或重新应用 CC Switch 配置可能覆盖地址。

**恢复原设置**时，先换回原地址，重启客户端，再到排队程序的终端按 Ctrl+C。程序不会自动修改配置或安装开机启动项。

## 参数和状态

| 启动参数 | 默认值 | 作用 |
| --- | --- | --- |
| `-port` | 15729 | 在 127.0.0.1 上监听的本机端口 |
| `-upstream-port` | 15721 | CC Switch 等本机代理的 HTTP 端口，需和监听端口不同 |
| `-limit` | 14 | 同一窗口内总共可以发出的请求数 |
| `-window` | 61s | 统计最近多长时间的请求，可填 30s、2m 等 |

健康接口的 `queued` 表示当前等待数，`waited_total` 表示累计需要等待的次数，`upstream_429` 表示收到的上游 429 次数。计数保存在内存里，重启后清零。

## 适用范围与隐私

- 上游仍返回 429 时，程序原样返回错误，暂停放行后续请求至少一个窗口。上游指定的 Retry-After 最多按 24 小时处理。程序不会自动重发失败请求。排队时间过长可能触发客户端超时。
- 只有经过同一进程的请求才共享计数。其他设备、上游自己的重试、令牌用量限制和账户余额都可能导致 429。此工具无法提高服务商额度，也不支持 WebSocket。
- 数据在内存里转发，包括请求正文和鉴权头。程序没有遥测，不记录密钥或对话。它只监听本机地址，检查 Bearer 格式，实际凭据由上游验证。请只在可信设备上使用，并确认上游端口属于你信任的程序。

## 从源码运行

安装 Go 1.24 或更高版本，在项目目录运行以下命令。自动化测试使用本机模拟服务。

```sh
go test ./...
go build -trimpath .
```

本项目使用 Go 标准库，由社区独立开发，与 OpenAI 和 CC Switch 没有官方关联。
