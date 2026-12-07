# Venus 预览代理片的技术设计

状态：draft
更新时间：2026-12-07

行为与验收见[规格](../specs/venus-preview-proxy.md)。本文写第 10a 步怎么做：现状、几个做法、数据怎么流、失败怎么走、代码放在哪、按什么顺序做。为什么要预转、代理片参数为什么这样定，见[成片页技术设计 · 决策 1](venus-cut.md#1-预览在网页里接着放代理片以配乐为时钟)，这里不重复。

## 现状与前提

基线：`origin/videocut-center` 的 `a50d8c0f`（2026-12-07）。

- **读的一侧已有**（第 10 步，#885）：`getVideoCutProxy` 经 [`venusmedia.go`](../../internal/videocut/app/venusmedia.go) 的 `Proxies` 接口打开代理片，支持 Range；`Options.Proxies` 为空时每段都回 `ErrProxyNotReady`。错误定义在 [`domain/venusproxy.go`](../../internal/videocut/domain/venusproxy.go)。契约里素材的 `proxy` 是可选的，网页没拿到时当作已转好（[决定](../decisions/2026-12-02-venus-cut-page.md#预览的代理片12-04)）。
- **视频交来的时点**：上传的视频经 `AddVenusAsset`，成片页新加的经 `addCutVenusAsset`（[`venusassets.go`](../../internal/videocut/app/venusassets.go)），这时 `venus_files` 记下 `asset_id` 与 `object_id`（#852 J1），相册的分析也从这里开始。读原片照 `frameOf` 的做法：用项目授权 `grants.Open(grantID, assetID)` 打开，核对 `object_id`。
- **导出的写法可以照搬**：导出有自己的协程 `RunVenusExports`（[`venusexport.go`](../../internal/videocut/app/venusexport.go)），按库里的顺序一次做一个，有唤醒通道；服务启动时 `restartVenusExports` 把渲染到一半的放回去、删掉中间文件；`removeOrphanFilms` 删掉没有项目的成片。
- **持久任务不合用**：剪辑中心的调度协程同一时刻只执行一个任务的一个步骤（[剪辑中心技术设计 · 持久任务](videocut-center.md#持久任务)），转码放进去会挡住生成。
- **FFmpeg Worker 没有“转成文件”的操作**：`stream` 出边播边转的分段 MP4，`segment` 出成片的一段 MPEG-TS，`assemble` 先写进 Worker 自己的 memfd 再整段回传（[剪辑中心技术设计 · FFmpeg Worker 的新操作](videocut-center.md#ffmpeg-worker-的新操作)）。编辑操作用 `Background` 优先级、4 个线程（`editThreads`）、nice 10（[`edit.go`](../../internal/ffmpegworker/edit.go)）。全机后台请求共 2 个槽位，剪辑中心与相册的剪辑分析各用 1 个（[`admission.go`](../../internal/ffmpegworker/admission.go)）。
- **数据目录在数据卷**：`ANAS_VIDEOCUT_ROOT=/srv/a-nas/data/videocut`，不占系统盘；数据卷离线时整个服务回 503。
- **现在交来的视频移不出项目**：`RemoveVenusFile` 只在上传前（`importing`、`pending`）可用，那时还没有代理片；上传后只能删整个项目。
- **已定的前提**（[决定](../decisions/2026-12-02-venus-cut-page.md#代理片转码92812-07)，12-07）：只用 CPU；转码和相册的分析同时跑；成片页插队；30 分钟指标不包括代理片；硬件转码等部署到实验 NAS 后再做。

## 核心决策

### 1. 单独一个代理片队列，照导出的写法

新加协程 `RunVenusProxies`：一次转一段，转完取下一段，没有活时睡到被唤醒或 1 分钟后再看。视频交来、成片页来要、导出结束时唤醒它。

- 不走持久任务：那个调度协程一次只跑一步，转码会挡住生成；任务的“需要处理”“取消”这些语义代理片也用不上。
- 一次只转一段：剪辑中心只有 1 个后台 FFmpeg 名额，见决策 3。

### 2. 状态记在 `venus_files` 上

`venus_files` 加几列，一次迁移加上：

| 列 | 含义 |
|---|---|
| `proxy` | `''`（还没交来视频）、`pending`、`ready`、`failed` |
| `proxy_reason` | 失败原因：`unreadable`、`source_gone`、`worker_failed` |
| `proxy_tries` | `worker_failed` 已经试了几次 |
| `proxy_due_at` | 重试或磁盘满后，最早什么时候再试 |
| `proxy_wanted_at` | 成片页最近来要的时间，插队用（决策 4） |

- 视频交来时，在记 `asset_id` 的同一个事务里把 `proxy` 设成 `pending`。
- 迁移时，已有 `asset_id`、`proxy` 为空的行改成 `pending`，就是规格里的“升级前已有的补排进队”。
- 示例作品不在 `venus_files` 里，不会被排队。
- 素材列表（`listVideoCutProjectAssets`）直接读这一列，`proxy` 在契约里改回必填。

**取下一段**：`proxy = 'pending'`、`proxy_due_at` 已到、项目还有授权的行里，`proxy_wanted_at` 不为空的先、新的先，再按 `asset_added_at` 从早到晚。

### 3. 和导出共用一个后台名额，导出来了转码停下

进程内加一个只有一个位置的“后台名额”，导出和转码都要先拿到它：

- 转码只在没有导出占着、也没有导出在等时拿。
- 导出拿名额时，如果转码占着，就取消转码那段的上下文，等它放手。被取消的那段删掉临时文件，`proxy` 保持 `pending`，不计重试次数，下一轮最先转它。
- 导出结束放手后唤醒转码协程。

这样剪辑中心同一时刻仍只发 1 个后台 FFmpeg 请求，和[准入与 CPU](videocut-center.md#ffmpeg-worker-的新操作)的约定一致。

### 4. 成片页插队

`VenusProxy` 回 `ErrProxyNotReady` 时，把这个项目所有 `pending` 的行的 `proxy_wanted_at` 设成现在，被要的这段再晚 1 毫秒，排在最前，然后唤醒转码协程。

- 正在转的那段不停，转完就轮到插队的。
- 播放器会对同一个项目反复来要，所以同一个项目 10 秒内只写一次库。
- 几个项目先后来要时，后来要的排在前面，就是“后来的成员在看，先顾他”。

### 5. FFmpeg Worker 的 `proxy` 操作：直接写进传来的文件

`internal/ffmpegworker` 是公共代码，从 `main` 拉分支提主干 PR（[剪辑中心分支规则](../development/videocut-center-branch.md)）。

| 项 | 做法 |
|---|---|
| 输入 | 2 个描述符：原片（只读），剪辑中心打开的临时文件（读写，必须是普通文件） |
| 参数 | 没有可调的。请求按 `DisallowUnknownFields` 解码，规格全由 Worker 定 |
| 命令 | 照 [#841 的复现命令](../research/venus-cut-preview-proxy.md#复现)：按拍摄方向转正，短边缩到 720（不足 720 不放大），`fps=30`，libx264 veryfast、crf 23、`-maxrate 4M -bufsize 8M`、`-g 30`、`yuv420p`、`-an -sn -dn`、`+faststart`；线程照 `editThreads`，nice 10，`Background` 优先级 |
| 输出 | FFmpeg 经 `/proc/self/fd/N` 写进第二个描述符。`+faststart` 写完会重新打开这个路径，把 `moov` 挪到文件头，所以输出不能是管道。Worker 先用 `fstat` 核对它是普通文件、可读写，否则回 `invalid_request` |
| 时限 | 先读原片时长，60 秒加时长的 2 倍，最长 2 小时 |
| 上限 | 输出超过“原片时长 × 4 Mbit/s × 1.5”时停下，回 `too_large` |
| 编码方式 | 只在一个函数里选，现在只有 libx264。以后加核显转码只改这里，剪辑中心不用动 |

### 6. 存放：每个项目一个目录，先写临时文件

- 正式文件：`videocut/proxies/<项目 ID>/<素材 ID>.mp4`；临时文件：`videocut/proxies/<项目 ID>/.incoming/<素材 ID>.mp4`，以 `O_EXCL`、0600 创建。
- 转完：临时文件 `fsync`，改名成正式文件，再 `fsync` 目录，最后在库里设 `ready`。设 `ready` 的事务里再查一次这行还在，不在了就删掉文件。
- `Open` 只在库里是 `ready` 时开正式文件，并核对传进来的 `objectID` 与这行的 `object_id` 相同（`objectID` 为空时不核对，见 `Proxies` 的注释）。

## 数据流

```text
网页上传完一段 ──AddVenusAsset──▶ venus_files: asset_id, object_id, proxy=pending
                                          │ 唤醒
                                          ▼
                         RunVenusProxies：取下一段（插队的先）
                                          │ 拿后台名额（导出来了就让）
                                          ▼
              grants.Open(授权, 素材) ──原片描述符──▶ FFmpeg Worker `proxy`
              .incoming/<素材>.mp4 ──临时文件描述符──▶        │
                                          ◀──────── 转完 ─────┘
                                          ▼
                         fsync、改名 → 库里设 ready（或 failed + 原因）
                                          ▼
成片页 ──getVideoCutProxy──▶ VenusProxy ──Proxies.Open──▶ 正式文件（Range）
        还没好：409 proxy_not_ready，并把这个项目插到队首
```

## 失败路径

| 情况 | 怎么判断 | 结果 |
|---|---|---|
| 原片读不了 | Worker 回 `unreadable`，或回 `too_large` | `failed(unreadable)`，不重试 |
| 原片不在了 | `grants.Open` 说资产不在、进了回收站，或打开的 `object_id` 和这行不同 | `failed(source_gone)` |
| 授权被撤销 | `grants.Open` 回授权错误。只有删项目时才会撤销 | 丢弃，不改状态：这行随项目一起删了 |
| Worker 出故障 | `ErrUnavailable`、`ErrInterrupted`、`ErrFailed`、超时、I/O 错误 | `proxy_tries` 加 1，1 分钟、2 分钟后再试；第 3 次还不行就 `failed(worker_failed)` |
| 被导出抢走名额 | 转码的上下文被决策 3 取消 | 删临时文件，仍 `pending`，不计次数 |
| 磁盘空间不足 | 创建或写临时文件时 `ENOSPC` | 仍 `pending`，`proxy_due_at` 设成 10 分钟后，记一条警告 |
| 服务重启 | 启动时 | 删掉所有 `.incoming/`；库里 `pending` 的照常排队 |
| 删项目 | `DeleteVenusProject` | 库里的行随项目删；事务提交后，正在转的是这个项目就取消，再删 `proxies/<项目 ID>/` |
| 删账号 | `RemoveAccount` | 在事务里先列出这位成员的 Venus 项目 ID，提交后照删项目的做法处理 |
| 漏删的目录 | 服务启动时对一次账 | `proxies/` 下没有对应项目的目录删掉，照 `removeOrphanFilms` |

每段转码开始、转完、失败、让给导出各记一条日志：项目 ID、素材 ID、原片时长、用时、速度、失败原因，不记文件名。

## 代码放在哪

| 位置 | 内容 |
|---|---|
| `internal/ffmpegworker/proxy.go`（主干 PR） | `OpProxy`、`ProxyRequest`、命令拼接、服务端处理；`protocol.go` 的 `Validate` 和描述符个数；命令参数测试与真实 FFmpeg 测试 |
| `internal/videocut/db/` | `venus_files` 的迁移；取下一段、设状态、插队、列出项目的代理片状态 |
| `internal/videocut/app/venusproxy.go` | `RunVenusProxies`、后台名额、`Proxies` 的默认实现、启动时的清理与对账；`Options.Proxies` 留给测试替换 |
| `internal/videocut/app/venusassets.go`、`venusexport.go`、`venus.go`、`projects.go` | 交来时设 `pending`；导出拿名额；删项目、删账号时删代理片 |
| `internal/videocut/app/venusmedia.go` | 去掉“owner is still to be decided”的注释；回 `ErrProxyNotReady` 时插队 |
| `api/components/videocut.yaml` | `proxy` 改回必填；运行 `make api` 更新生成的类型 |
| `internal/videocut/app/store.go` | 启动时清理、对账，起 `RunVenusProxies` |

## 实施顺序

一个功能一个 PR（本分支），下面每项是一个子 issue，对应其中一个或几个提交。第 1 项是公共代码，单独提主干 PR。

| # | 内容 | 依赖 | 怎样验证 |
|---|---|---|---|
| 1 | FFmpeg Worker 的 `proxy` 操作（主干 PR） | 无 | 命令参数测试；用横拍、竖拍、HEVC 10-bit 短样片真实转一次，ffprobe 核对规格与 `moov` 位置 |
| 2 | 代理片状态与契约：迁移、交来设 `pending`、素材列表给 `proxy`、`Proxies` 的默认实现、`proxy` 改回必填 | 无 | 单元测试：状态、`Open` 的三种结果、Range；契约测试 |
| 3 | 转码队列：`RunVenusProxies`、重试、磁盘满、重启清理、日志；先用假的转码接口测通 | 2；接真实转码要 1 | 单元测试：状态推进、三类失败、重启 |
| 4 | 导出让路与成片页插队 | 3 | 单元测试：导出取消正在转的那段、导出完接着转；插队顺序与 10 秒节流 |
| 5 | 清理：删项目、删账号、启动对账 | 3 | 单元测试：文件和正在转的任务都没了 |
| 6 | 验收：shared-dev 限 8 线程自测，实验 NAS 完整走一遍，记下用时 | 1–5 | 规格的验收证据；用时写进[调研记录](../research/venus-cut-preview-proxy.md) |

第 1 项要等维护者审，最先提；2 和 3 不等它，先用假的转码接口做。

## 考虑过的替代方案

- **放进剪辑中心的持久任务**：能复用租约、重试和重启恢复。但调度协程同一时刻只跑一步，转一套素材要二十多分钟，这期间别的项目的生成都得等。没选。
- **照 `assemble` 先写进 Worker 的 memfd 再回传**：Worker 不用碰外面的文件。但 4 GB 的原片能转出几百 MB，计入 FFmpeg 的 3 GiB 内存上限，几路一起就会被杀；回传还要多拷一遍。没选。
- **导出来时等正在转的那段转完**：不浪费已转的部分。但 20 分钟的 4K 原片在 NAS 上约要 16 分钟，导出要跟着等这么久。选了停下重转，最多浪费一段。
- **插队时也停掉正在转的那段**：被要的那段能早几十秒。但正在转的往往也是同一批素材，停掉白费；导出才值得抢。没选。
- **按内容对象存、跨项目共用**：同一段视频在两个项目里只转一次。但 Venus 每个项目上传自己的原片，同一内容进两个项目很少；按项目存，删项目时整个目录一删就行。没选。
- **只转成片用到的、不预转、只转浏览器播不了的**：#841 实测都达不到 M6-1，12-04 已否（[决定](../decisions/2026-12-02-venus-cut-page.md#预览的代理片12-04)）。
- **现在就做核显转码**：shared-dev 是 WSL2，打不开核显，测出来也代表不了 NAS；12-07 定部署到实验 NAS 后再做（[决定](../decisions/2026-12-02-venus-cut-page.md#代理片转码92812-07)）。

## 风险

- **后台槽位被占得更久**：全机后台请求只有 2 个槽位。转码和相册的分析同时跑时，相册的缩略图、影视与音乐扫描要等，而一套素材要转二十多分钟。应对：每段是一个单独的请求，段与段之间别的后台工作能拿到槽位；在实验 NAS 上量缩略图等了多久，太久再调槽位（[FFmpeg 槽位的决定](../decisions/2026-10-21-ffmpeg-worker-slots-and-memory.md)）。
- **耗时**：只用 CPU，30 分钟大疆 4K 素材在 NAS 上约 24 分钟（推算），还没算和分析抢 CPU。30 分钟指标不包括代理片，但这段时间里成片页会有灰块，靠插队缓解。部署到 NAS 后做核显转码。
- **磁盘**：#841 量的代理片每分钟素材约 20–30 MB，一套 30 分钟的素材约 0.6–0.9 GB，存在数据卷，删项目时回收。
- **开发机和 NAS 不同**：shared-dev 是 24 线程的 WSL2，还和别人共用。自测时把容器限成 8 线程，耗时只看 NAS 上量的数。

## 关联

- 规格：[Venus 预览代理片](../specs/venus-preview-proxy.md)、[Venus 成片页](../specs/venus-cut.md)
- 技术设计：[成片页 · 决策 1](venus-cut.md#1-预览在网页里接着放代理片以配乐为时钟)、[剪辑中心 · FFmpeg Worker 的新操作](videocut-center.md#ffmpeg-worker-的新操作)、[剪辑中心 · 持久任务](videocut-center.md#持久任务)
- 决定：[预览的代理片（12-04）](../decisions/2026-12-02-venus-cut-page.md#预览的代理片12-04)、[代理片转码（12-07）](../decisions/2026-12-02-venus-cut-page.md#代理片转码92812-07)、[FFmpeg 槽位](../decisions/2026-10-21-ffmpeg-worker-slots-and-memory.md)
- 调研：[成片页预览的代理片](../research/venus-cut-preview-proxy.md)
- 代码：[`venusmedia.go`](../../internal/videocut/app/venusmedia.go)、[`venusexport.go`](../../internal/videocut/app/venusexport.go)、[`venusassets.go`](../../internal/videocut/app/venusassets.go)、[`ffmpegworker/edit.go`](../../internal/ffmpegworker/edit.go)、[`ffmpegworker/admission.go`](../../internal/ffmpegworker/admission.go)
- issue：[#928](https://github.com/zhongwater123/A-NAS/issues/928)（父 issue [#689](https://github.com/zhongwater123/A-NAS/issues/689)）
