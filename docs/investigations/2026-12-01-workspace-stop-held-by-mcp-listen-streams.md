# agent 开着的 MCP 监听流让共享工作区服务停止时等满 15 秒，并以失败退出

状态：fixed
更新时间：2026-12-01

## 症状与影响

结论：Claude Code 连着共享工作区时，会在 MCP 端点上一直开着一个 `subscriptions/listen` 流。服务停止时 Go 的 `http.Server.Shutdown` 只等它、不结束它，所以每次停止都等满 15 秒，再掐断这些流，进程以 1 退出，systemd 把这次停止记为失败。修复后，这些监听流的上下文在停止开始时结束，几毫秒内正常收尾，其他请求照旧在宽限期里做完，停止不再失败。

2026-12-01 18:45 实验 NAS 从 `885a64f9` 升级到 `5e37be55`。apt 停旧版 `anas-workspace.service`：

- 18:45:57 `Stopping anas-workspace.service`；
- 18:46:12 `{"level":"ERROR","msg":"A-NAS workspace service stopped","error":"context deadline exceeded"}`，`Main process exited, code=exited, status=1/FAILURE`，`Failed with result 'exit-code'`；
- 18:46:16 新版本正常启动。

影响：升级多等 15 秒（`prerm` 的 `systemctl stop … || true` 不因失败中断升级）；单元在下次启动前处于 failed；连着的 agent 的流被掐断，而不是正常结束。剪辑中心服务用同一段生命周期代码（`internal/storeservice`），当时没有长请求，5 毫秒停完。

## 最小复现

1. `go test ./internal/workspaceservice -run TestStoppingEndsAnAgentsListenStream`：官方 Go SDK 的客户端设了 `ToolListChangedHandler`，经产品服务的 agent 姿态连上真实的共享工作区服务，开着 `subscriptions/listen`，然后停止服务。
2. 修复前：等满 15 秒，`Run` 返回 `context deadline exceeded`，产品服务的代理记 `httputil: ReverseProxy read error during body copy: unexpected EOF`，与实机日志一致。修复后：0.02 秒，流正常结束（`io.EOF`）。

## 观察事实

- Caddy 在 18:46:12.439（`Stopping` 后整 15 秒）记了 6 条 `aborting with incomplete response`，错误都是 `reading: unexpected EOF`。6 个请求都是 `POST /api/v1/workspace/mcp`，请求头 `Mcp-Method: subscriptions/listen`、`Mcp-Protocol-Version: 2026-07-28`、`User-Agent: claude-code/2.1.330 (claude-desktop, …)`，来自同一台局域网电脑。同一毫秒，产品服务记了 6 条 `ReverseProxy read error during body copy: unexpected EOF`。
- MCP 协议 2026-07-28（SEP-2575，无状态 MCP）用 `subscriptions/listen` 取代旧的 GET 流：客户端 POST 一个请求，服务先以 SSE 回确认，然后一直开着，推送 `tools/list_changed` 等通知。官方 Go SDK v1.8.0 的 `Server.subscriptionsListen`（`mcp/server.go`）在有订阅时阻塞在 `<-ctx.Done()`；无状态模式下这个上下文来自 HTTP 请求，SDK 对 listen 打开了 `shouldPropagateCancellation`（`mcp/streamable.go`）。`internal/workspacemcp` 有工具，SDK 默认宣告 `tools.listChanged`，所以 Claude Code 的每个会话都开一条。
- Go 的 `http.Server.Shutdown` 关闭监听后无限期等活动连接回到空闲，不中断它们，也从不取消处理中请求的上下文。文档把通知长连接的事留给调用方，给的钩子是 `RegisterOnShutdown`（文档举的例子是 WebSocket 这类接管了的连接）。
- 旧的 `storeservice.Run` 在超时后 `server.Close()` 并返回错误，`cmd/anas-api/main.go` 的共享工作区与剪辑中心分支记 ERROR 后 `os.Exit(1)`。产品服务遇到同样情况时记警告、关闭连接，不算失败。

## 假设

| 假设 | 验证方法 | 结果 |
|---|---|---|
| 共享工作区页面的“正在看”与在场信息是长连接 | 读 `internal/workspace/live.go` 与 `internal/workspaceapi` | 否定：是普通的 `PUT`、`DELETE` 与轮询，没有流 |
| MCP 的 GET 独立 SSE 流 | 读 SDK 的 `serveStateless` | 否定：无状态模式对 GET 回 405 |
| Claude Code 的 `subscriptions/listen` 流 | Caddy 日志；链路测试修复前后 | 证实 |

## 根因

`Shutdown` 不结束等在自己上下文上的请求，而监听流只在上下文结束或连接断开时返回。停止因此等满宽限期，再由 `Close` 掐断；`Run` 把超时当作错误返回，进程以 1 退出。

## 修复与回归证据

- 修复：[`storeservice.Run`](../../internal/storeservice/storeservice.go) 只结束服务用 `EndsAtStop` 指定的长等待请求：共享工作区指定的是 agent 的监听流（`subscriptions/listen` 与 GET 事件流，[`workspaceapi.WaitsForTheAgent`](../../internal/workspaceapi/workspaceapi.go)）。登记在 `RegisterOnShutdown` 的钩子在停止开始、监听关闭后结束它们的上下文，监听流随即以正常结果结束。其他请求（工具调用、上传与下载）照 #192 在宽限期里做完：一次性传输链接在读请求体之前就用掉，取消它们会让正在传的文件失败（维护者 2026-12-03 选定只结束监听流）。宽限期过后仍开着的请求只会来自不看上下文的处理：记警告 `requests still open when stopping were cut off`，关闭连接，`Run` 正常返回，与产品服务一致（维护者 2026-12-01 选定）。被掐断的处理还占着存储时，`Run` 再等至多 2 秒，之后不关存储就退出（记警告），整个停止留在单元 20 秒的 `TimeoutStopSec` 之内。
- 测试：

| 测试 | 修复前 | 修复后 |
|---|---|---|
| [`TestStoppingEndsRequestsThatWaitOnTheirContext`](../../internal/storeservice/storeservice_test.go)：一个只等上下文的请求开着时停止 | 15.01 秒，`context deadline exceeded` | 0.01 秒，请求完整答完，`Run` 返回 nil |
| [`TestStoppingEndsAnAgentsListenStream`](../../internal/workspaceservice/chain_test.go)：SDK 客户端经产品服务开着 `subscriptions/listen` 时停止 | 15.02 秒，`context deadline exceeded`，代理 `unexpected EOF` | 0.02 秒，流以 `io.EOF` 结束 |
| [`TestStoppingCutsOffARequestThatOutlastsTheGrace`](../../internal/storeservice/storeservice_test.go)：不看上下文的请求超过宽限期 | 不涉及（新行为） | 请求被掐断，记警告，`Run` 返回 nil |
| [`TestStoppingLetsOrdinaryRequestsFinish`](../../internal/storeservice/storeservice_test.go)：普通请求进行中时停止 | 不涉及（#192 的行为） | 请求带着完整的上下文做完，`Run` 返回 nil；若停止结束所有请求，这一项失败 |

## 后续工作

- 产品服务（`cmd/anas-api/main.go` 的 `serve`）同样不取消请求的上下文。单独重启 `anas-api`、共享工作区服务还在时，经它转发的监听流会让它等满 15 秒再掐断（只记警告）。按代码推断，未实测。
- 相册、分享、家庭服务各有一份同样的生命周期副本（见 `storeservice` 的包说明），没有改，宽限期后仍以 1 退出。相册的视频播放是长请求，停止时可能同样等满宽限期，未核实。
- Claude Code 在监听流正常结束后是否重新打开，未核实；工具调用是独立的 POST，不受影响。

## 关联

- 规格：不涉及
- ADR：[0040](../adr/0040-let-members-agents-edit-shared-pages-through-agent-tokens.md)
- 架构：[共享工作区](../architecture/shared-workspace.md#接口)
- 运行手册：[已部署功能的实机验收手册](../runbooks/accept-features-on-experimental-nas.md#共享工作区)
