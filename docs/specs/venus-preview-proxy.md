# Venus 预览代理片（第 10a 步）

状态：draft
更新时间：2026-12-07

## 目标

每段素材上传完，剪辑中心就把它转成一份预览代理片，成片页的预览才有画面。

成片页的播放器、灰块“加载中”、素材的 `proxy` 状态和 409 都有了（[#837](https://github.com/zhongwater123/A-NAS/issues/837)），但服务端还一份代理片都不出：`Options.Proxies` 为空，每段都回 `proxy_not_ready`。本规格补上这一步，issue 是 [#928](https://github.com/zhongwater123/A-NAS/issues/928)。

为什么要预转、参数为什么这样定，见[成片页技术设计 · 决策 1](../architecture/venus-cut.md#1-预览在网页里接着放代理片以配乐为时钟)、[决定记录](../decisions/2026-12-02-venus-cut-page.md#预览的代理片12-04)和 [#841 的实测](../research/venus-cut-preview-proxy.md)。

## 非目标

- 硬件转码（核显 Quick Sync）。这一版只用 CPU；部署到实验 NAS 后再在 NAS 上测、写核显转码（[决定](../decisions/2026-12-02-venus-cut-page.md#代理片转码92812-07)）。
- 为“上传完到成片可看 ≤30 分钟”提速。这条指标不包括代理片（同一决定）。按 #841 推算，只用 CPU 时 30 分钟大疆 4K 素材在 NAS 上约要 24 分钟。
- 网页一侧：灰块“加载中”、加载失败与重试、置灰“无法预览”，已有（#837），实测在 [#913](https://github.com/zhongwater123/A-NAS/issues/913)。
- 示例作品的代理片：随示例一起装，不现转（[#910](https://github.com/zhongwater123/A-NAS/issues/910)）。
- 相册自己的边播边转。
- 首版剪辑中心（非 Venus）的项目。

## 规则

### 代理片是什么

- 720p（按短边）、H.264、30 帧、无声的 MP4，每秒一个关键帧，`+faststart`。参数照 [#841 的复现命令](../research/venus-cut-preview-proxy.md#复现)：libx264 veryfast、crf 23、`-maxrate 4M -bufsize 8M`、`-g 30`、`yuv420p`。
- 短边不到 720 的素材不放大，照原尺寸转。
- 竖拍的素材按拍摄方向转正后再缩放，和相册播放时看到的方向一致。

### 转哪些、什么时候转

- 剪辑项目里的每段视频都转，不管成片有没有用到。候选每个音乐槽 6–8 个，加起来覆盖大部分素材，只转用到的省不了多少（[#841](../research/venus-cut-preview-proxy.md)）。
- 一段视频交给项目（拿到 `asset_id` 与 `object_id`，[#852](https://github.com/zhongwater123/A-NAS/issues/852) J1）就排队，不等整批传完。上传中断（`upload_interrupted`）时，已经交来的照样转。
- 成片页新加的视频，交来时同样排队。
- 升级前已经交来、还没有代理片的视频，服务启动时补排进队。
- 排队按视频交来的先后，成片页来要的插队（见下一节）。

### 排队、插队与分 CPU

- 这一版只用 CPU。FFmpeg 线程数照编辑操作的上限（`editThreads`，现在是 4），以 nice 10 运行，用 `Background` 优先级，不挤占相册的即时转码和预览取帧。
- 剪辑中心同一时刻只发 1 个后台 FFmpeg 请求（[剪辑中心技术设计 · 准入与 CPU](../architecture/videocut-center.md#ffmpeg-worker-的新操作)），转码和导出共用这一个名额：
  - 导出优先：有导出在等时，不再开始新的一段转码；正在转的那段停下，删掉半截文件，回到队首，导出完再转。成员在等导出，代理片晚几分钟只影响灰块。
  - 名额空着时才转代理片。
- **成片页插队**：成片页来要某段视频的代理片（`getVideoCutProxy`）而它还是 `pending` 时，这个项目还在排队的视频挪到队首，被要的这段排第一。正在转的那段不停，转完就轮到它们。几个项目先后来要时，后来要的排在前面。
- 相册的剪辑分析和转码同时跑，不排先后（[决定](../decisions/2026-12-02-venus-cut-page.md#代理片转码92812-07)）。

### 状态

每段视频的代理片有三种状态，就是契约里的 `VideoCutProjectAsset.proxy`：

| 状态 | 什么时候 | `getVideoCutProxy` | 成片页 |
|---|---|---|---|
| `pending` | 排队中或正在转 | 409 `proxy_not_ready` | 灰块“加载中” |
| `ready` | 转好了 | 200，支持 Range | 播放 |
| `failed` | 转不了 | 409 `proxy_failed` | 已导入素材里置灰、标“无法预览”（[决定记录](../decisions/2026-12-02-venus-cut-page.md)第 46 条） |

- 服务端开始出代理片后，素材列表里的 `proxy` 改回必填（见 `api/components/videocut.yaml` 里 `proxy` 的说明），网页不再把“不带 `proxy`”当作已转好。
- 失败时记下原因，只给日志和测试看，页面上只说“无法预览”：

| 原因 | 什么时候 | 怎么处理 |
|---|---|---|
| `unreadable` | FFmpeg 读不了这段原片，或转出来是空的 | 直接 `failed`，不重试 |
| `source_gone` | 原片已不在相册、进了回收站，或内容和项目记的 `object_id` 不同 | 直接 `failed` |
| `worker_failed` | FFmpeg Worker 退出、超时或 I/O 出错 | 1 分钟、2 分钟后各重试一次，仍失败才 `failed` |

- 剪辑项目的数据卷空间不足时，不算这段失败：这段留在 `pending`，转码暂停，每 10 分钟再试。

### 存放与清理

- 代理片放在剪辑中心数据目录里，每个项目一个目录：`videocut/proxies/<项目 ID>/<素材 ID>.mp4`。数据目录在数据卷上，不占系统盘。
- 转的时候先写进同一目录下的临时文件，写完、落盘后再改名成正式文件，所以不会出现半截的“已转好”。
- 服务启动时：删掉所有临时文件；把上次停在“正在转”的视频放回队里重转。
- 这些时候代理片一起删，正在转的那段停下：
  - 删除项目；
  - 删除账号（`ForgetStep("videocut")`）；
  - 视频移出项目。
- 原片留在相册，不删。
- 服务启动时对一次账：没有对应项目的代理片目录删掉，和配乐副本的回收一样（[剪辑中心技术设计 · 剪辑中心的数据](../architecture/videocut-center.md)）。

### FFmpeg Worker 的新操作

`internal/ffmpegworker` 是公共代码，按[剪辑中心分支规则](../development/videocut-center-branch.md)先从 `main` 拉分支提主干 PR，合进 `main` 后再同步进 `videocut-center`。

- 新操作 `proxy`：输入 2 个描述符，一个是原片（只读），一个是剪辑中心打开的临时文件（读写）。Worker 让 FFmpeg 写进这个描述符；`+faststart` 要回头重写文件头，所以输出必须能重新打开和读写，不能是管道。不像 `assemble` 那样先写进 Worker 的 memfd：4 GB 的原片转出的代理片可能有几百 MB，会占掉 FFmpeg 的 3 GiB 内存上限。
- 请求里没有可调的参数，规格全由 Worker 定，请求按 `DisallowUnknownFields` 解码。
- 选编码方式的地方只有一处，现在只有 libx264。以后加硬件转码时只改这一处，剪辑中心的代码不用动。
- 时限按原片时长算：60 秒加原片时长的 2 倍，最长 2 小时。超时按 `worker_failed` 处理。
- 输出超过“原片时长 × 4 Mbit/s × 1.5”时停下，回答 `too_large`，按 `unreadable` 处理。

### 日志

- 每段转码开始、转完、失败各记一条日志：项目 ID、素材 ID、原片时长、用时、速度（原片时长 ÷ 用时）、失败原因。不记文件名。
- 管理员在日志应用里按 `anas-videocut` 就能看到转到哪一段、为什么失败、排了多久，不用 root。

## 场景

### 上传中就开始转

- Given：成员勾了 20 段素材，点了“开始生成”，素材开始上传。
- When：第 1 段传完，交给了项目。
- Then：这段的 `proxy` 是 `pending`，剪辑中心开始转它；后面的素材还在传。转好后 `proxy` 变成 `ready`，`getVideoCutProxy` 回 200。

### 成片页播放转好的镜头

- Given：生成完成，成片用到的视频代理片都已 `ready`。
- When：成员在成片页点一个镜头，再从头连播。
- Then：0.5 秒内出画面，连播 10 段不黑（M6-1）。

### 一段转不了

- Given：一段原片 FFmpeg 读不了。
- When：轮到它转码。
- Then：它的 `proxy` 直接变成 `failed`，日志记下 `unreadable`。成片页里用到它的镜头 10 秒后显示“这段画面加载失败”，已导入素材里它置灰、标“无法预览”；其他镜头照常播放。

### 转到一半服务重启

- Given：一段视频正在转。
- When：剪辑服务重启。
- Then：临时文件被删掉，这段仍是 `pending`，重新排队从头转；转好后只有一份完整的代理片。

### 导出时让路

- Given：一段视频正在转码，另一个项目点了“导出”。
- When：导出排进剪辑中心的后台名额。
- Then：正在转的那段停下、删掉半截文件、回到队首；导出照常开始。导出结束后，转码从这段接着往下。

### 成片页插队

- Given：项目 A 有 30 段视频在排队，项目 B 的视频排在后面，正在转 A 的一段。
- When：B 的成员打开成片页，播放器来要 B 的第 3 段代理片，它还没转好。
- Then：接口回 409 `proxy_not_ready`，页面显示灰块“加载中”。A 那段转完后，下一段就转 B 的第 3 段，接着转 B 其余没转的视频，再回到 A。

### 删除项目

- Given：项目里有转好的、正在转的和排队中的代理片。
- When：成员删除这个项目。
- Then：正在转的那段停下，`videocut/proxies/<项目 ID>/` 整个删掉，队里这个项目的视频都移走；原片还在相册里。

## 边界与失败

- 数据卷离线或只读时，整个服务回 503 `videocut_unavailable`，转码也停，恢复后接着排队。
- 项目授权被撤销（删除项目的过程中）时，正在转的那段读不了原片，停下并丢弃，不记 `failed`。
- 同一段视频不会同时转两次：队里按“项目 ID + 素材 ID”去重。
- 重复交来同一段视频（同一个 `requestKey`）不重复排队。
- 网页一直拿不到代理片时，按 M6-1 显示“加载中”，10 秒后显示“这段画面加载失败”和“重试”。

## 验收证据

- 单元测试：
  - 状态推进：交来即 `pending`，转好 `ready`，失败按原因进 `failed` 或重试；
  - 重启：临时文件被删，停在半路的视频重新排队；
  - 删除项目、删除账号、视频移出项目：代理片没了，正在转的那段停下；
  - 导出让路：导出排队时转码停下，导出结束后接着转；
  - 插队：来要还没转好的代理片时，这个项目的视频挪到队首、被要的那段最先，正在转的那段不受影响；
  - 契约：素材列表的 `proxy` 必填，`getVideoCutProxy` 的 200、409 两种回答和 Range。
- FFmpeg Worker 的 `proxy` 操作有命令参数测试，并用短样片（横拍、竖拍、HEVC 10-bit 各一段）真实转一次，用 ffprobe 核对尺寸、帧率、编码、关键帧间隔、没有音轨和 `moov` 在文件开头。
- shared-dev 上，在限成 8 个线程的容器里跑一遍评测素材，确认转码和导出、分析同时跑时不出错（开发与自测环境，见[开发环境 · 共享开发服务器](../development/LOCAL_ENVIRONMENT.md#共享开发服务器)）。
- 实验 NAS 上用一套评测素材从头走一遍：
  - 上传中，素材的 `proxy` 从 `pending` 变成 `ready`；
  - 成片页点镜头 0.5 秒内出画面，连播 10 段不黑；
  - 一段原片转失败时，成片页置灰、标“无法预览”，其他镜头照常；
  - 转到一半重启服务，接着转，不留半截文件；
  - 删除项目后代理片和正在转的任务都没了，原片还在相册。
- 记下 NAS 上转完整一套素材的实际用时，以及和分析同时跑时两边各慢多少，写进[调研记录](../research/venus-cut-preview-proxy.md)，作为以后写核显转码的基准。

## 关联

- 架构：[成片页技术设计 · 决策 1](../architecture/venus-cut.md#1-预览在网页里接着放代理片以配乐为时钟)、[剪辑中心技术设计 · FFmpeg Worker 的新操作](../architecture/videocut-center.md#ffmpeg-worker-的新操作)
- ADR：[ADR 0038](../adr/0038-keep-montage-media-in-the-photo-library.md)（原片留在相册）、[ADR 0041](../adr/0041-edit-venus-films-on-one-timeline-per-project.md)
- 决定：[预览的代理片（12-04）](../decisions/2026-12-02-venus-cut-page.md#预览的代理片12-04)、[代理片转码（12-07）](../decisions/2026-12-02-venus-cut-page.md#代理片转码92812-07)
- 调研：[成片页预览的代理片](../research/venus-cut-preview-proxy.md)
- 规格：[Venus](venus.md)、[Venus 成片页](venus-cut.md)
- 代码：[`internal/videocut/app/venusmedia.go`](../../internal/videocut/app/venusmedia.go)（`Proxies` 接口）、[`internal/videocut/domain/venusproxy.go`](../../internal/videocut/domain/venusproxy.go)、[`internal/ffmpegworker/edit.go`](../../internal/ffmpegworker/edit.go)（编辑操作的线程数与 nice）
- 测试：[`internal/videocut/app/venusmedia_test.go`](../../internal/videocut/app/venusmedia_test.go)
- issue：[#928](https://github.com/zhongwater123/A-NAS/issues/928)（父 issue [#689](https://github.com/zhongwater123/A-NAS/issues/689)）
