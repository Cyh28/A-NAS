# Venus 开始页与准备页的技术设计

状态：draft
更新时间：2026-11-30

行为与验收见[规格](../specs/venus-start-prepare.md)。本文写怎么做、为什么这么做。网页分层、插槽、能力接口与资源分级沿用[剪辑中心 · Venus 改版的网页结构](videocut-center.md#venus-改版的网页结构)，这里只写开始页与准备页新增或改动的部分。

## 现状与前提

**代码现状**（`videocut-center`，2026-11-30，`53adbfb4`）：

- **网页**：骨架已有（[#695](https://github.com/zhongwater123/A-NAS/issues/695)）。
  - `screens/start/StartPage.tsx` 与 `screens/prepare/PreparePage.tsx` 只有布局和 `<Slot id="M…">` 占位。
  - `app/features.ts` 里的 `useLocalImport` 只记文件列表、建项目，不读文件。`read` 固定为 `false`。
  - `useSelection`、`useSettings`、`useGenerate` 已接契约。
  - `useUpload` 只有“上传中断后继续”。
- **契约**：Venus 的接口都在 `api/paths/videocut.yaml`。下面这些已能覆盖开始页与准备页的大部分：
  - 建项目只收文件清单（`POST /projects`），读完一段报一段（`POST /projects/{id}/files`）；
  - 勾选与星标（`PATCH /selection`），设置（`PATCH /settings`）；
  - 报到（`POST /heartbeat`）；
  - 导入歌（`POST /song/import`）；
  - 开始生成（`POST /generate`，只在待生成时可调），交素材（`POST /assets`）。
- **服务端**：
  - 剪辑服务给这 29 个操作都挂了回答 501 的路由（`internal/videocut/protocol/handler.go`）。
  - 首版的配乐收存与 allin1 分析（`app/songs.go`、`app/jobmusic.go`）、项目授权与撤销（`app/projects.go`）可以沿用。
  - 首版的 `projects` 表按批次建模，不合 Venus 的状态机。
- **上传**：
  - 相册的网页上传是一个文件一个 multipart 请求，断了整段重传（`web/src/photos/api.ts` 的 `uploadPhoto`）。
  - 传输中心已经用 tus 断点续传：浏览器端 tus-js-client（`web/src/transfers/store.ts`），服务端 tusd（`internal/transfersapi/uploads.go`，[ADR 0019](../adr/0019-resume-uploads-over-tus-with-broker-held-files.md)）。

**已定前提**：

- 2026-11-30 用户与产品经理的决定见[决定记录](../decisions/2026-11-30-venus-start-prepare.md)：导入完才能生成、按小节切、五个风格按钮、成片长度固定、导入歌的限制、只做内置曲库，以及断点续传。
- 原片传进相册（[ADR 0038](../adr/0038-keep-montage-media-in-the-photo-library.md)），删作品不删原片（[ADR 0041](../adr/0041-edit-venus-films-on-one-timeline-per-project.md)）。

**约束**：

- 实验 NAS 经局域网 HTTP 访问，不是安全上下文。WebCodecs 和 File System Access API 都用不了，所以首帧只能用 `<video>` 解码，刷新后也拿不回本机文件。
- 浏览器的 `<video>` 只能解码浏览器支持的编码。Windows 上的 HEVC 依赖系统扩展。
- 剪辑服务的请求体上限是 64 KiB。

## 核心决策

### 1. 本机导入在浏览器里读，读完一段报一段

- **读元数据**：用成熟的库读文件头，不手写 MP4/MOV 解析器（[AGENTS.md 的“不重复造轮子”](../../AGENTS.md#不重复造轮子)）。
  - 要读的是时长、尺寸、旋转、拍摄时间和时区。
  - 候选 mediainfo.js 和 mp4box.js，在三套评测素材上比较能否读出 iPhone 的 `com.apple.quicktime.creationdate`（带时区）和安卓 MP4 的拍摄时间，再选一个。比较结果写进[研究](../research/venus-local-import.md)。
- **读首帧**：`<video preload="metadata" muted>` 跳到第 0.1 秒，画到 canvas，存成 JPEG 的 `Blob`。实测 106 段 4K HEVC 约 3 秒读完（[研究](../research/venus-local-import.md)）。
- **并行与存放**：
  - 同时读 4 段，读取队列放在 `app/resources.ts` 旁边；
  - 本机文件、读出的元数据和首帧 `Blob` 是桌面级资源，关剪辑窗口不丢；
  - 每个页面显示时，再由 `Blob` 生成自己的 objectURL。
- **报给服务端**：每读完一段（或读取失败），用 `POST /projects/{id}/files` 报上这段的元数据。服务端据此算“导入中 → 待生成”，网页不自己判状态。
  - 项目建立之前（开始页还没点“下一步”）只记在本机，点“下一步”时一次带上已读的部分。

### 2. 项目与状态在服务端按 Venus 重写

- **新表**：项目、文件清单两张，迁移带 `Down`（ADR 0034 决定 1）。首版的 `projects`、`batches` 表在 Venus 接好后再删，不在这个功能里删。
- **状态转换**：
  - 建项目、报读完的段时，服务端检查清单里是否每段都已读或读取失败；是就转为“待生成”。
  - 这样 PRD M3-1、M3-2、M4-5 里“没读完也能点”的路径不存在，`POST /generate` 维持“只在待生成时可调”，不用改。
- **名称**：
  - 服务端在每次勾选或报读之后，按勾选的段的拍摄日期重算，点“开始生成”时固定；
  - 同名时在后面加序号；
  - 规则写成一个纯函数，单独测试。
- **报到清扫**：每 30 秒扫一次。导入中的项目 2 分钟没报到就删；上传中的项目 2 分钟没有上传进度、也没报到，就转为上传中断（[网页报到](../specs/venus.md#网页报到)）。

### 3. 设置与曲库

- **内置曲库**：
  - 10 到 20 首随剪辑服务发布；
  - 离线算好段落、拍点、主歌加副歌的区间和 15 秒高潮起点，与歌一起打包；
  - 每首标情绪，以及是否固定显示（快中慢各一首）；
  - 试听沿用 `GET /songs/{id}/audio`，它已支持 Range，网页按 `highlightStart` 从高潮起点播。
- **成员音乐库**：`PUT /projects/{id}/song`（成员自己音乐库里的歌）初版不接，从契约里删掉，连同网页替身。
- **剪辑风格**：
  - 目录给四个预设（智能推荐、人物优先、风景优先、时间顺序）；
  - 设置加一个自定义文字字段，最多 1 万字，远低于 64 KiB；
  - 选“自定义”时风格 id 为 `custom`。三个预设怎么影响选片，由算法侧在实施子票里定，写进[编辑模型](../specs/venus.md#编辑模型)。
- **比例**：设置加“自动还是手动”。自动时由服务端按勾选的段的横竖多数算，横竖各半取横屏；成员选过之后变手动，不再重算。

### 4. 开始生成后用 tus 把原片传进相册

- **相册加 tus 上传**：
  - 相册加一个 tus 上传端点，复用传输中心的 tusd 处理和浏览器端的上传队列（`transferStore`）；
  - 分片写进相册的暂存区，传完由相册按现有规则建视频资产（格式校验、去重、派生任务）；
  - 相册网页自己的上传也改走它，原有的 multipart 端点保留到相册网页切换完成。
- **Venus 的上传**：
  - `POST /generate` 成功后，`useUpload` 按拍摄时间把勾选且读成功的段交给上传队列；
  - 每段传完拿到相册的资产 id，调 `POST /projects/{id}/assets` 交给项目，服务端从这时开始分析这一段；
  - 上传队列是桌面级资源，关剪辑窗口不停。
- **去重**：同一文件（名称、大小、修改时间相同）已经传进相册的不重传，直接交资产 id。

## 接口变更

改完运行 `make api`，同步改 `web/src/videocut/mocks/`。

| 接口或类型 | 改动 | 原因 |
|---|---|---|
| `VideoCutLocalFile`、`VideoCutProjectFile` | 加 `readFailed`；读取失败的段 `read` 也为 `true` | 读取失败算读完，服务端要分得出来，失败的段不上传 |
| `VideoCutCatalog` | `songs` 去掉最多 3 首；每首加 `mood`、`highlightStart`、`pinned`；`styles` 改成四个预设 | 内置曲库 10 到 20 首，按情绪分组 |
| `VideoCutSettings`、`PATCH /settings` | 加 `aspectMode`（`auto`/`manual`）与 `styleText`（≤10000 字） | 比例自动与手动；自定义风格 |
| `PUT /projects/{id}/song` | 删除 | 初版不接成员音乐库 |
| `VideoCutProjectSummary` | 写明按 `updatedAt` 排；加封面的来源（首帧或成片首帧的秒数） | PRD“按最近修改排”；生成后封面是成片首帧 |
| 相册 | 新增 tus 上传端点（在 `api/paths/photos.yaml`） | 断点续传 |

`POST /generate` 不改：本来就只在待生成时可调。

## 数据流

```
开始页拖入文件
  → 本机清单（桌面级）→ 读取队列，4 路：元数据库 + <video> 首帧
  → 点“下一步”：POST /projects（清单 + 已读部分）→ 项目“导入中”
  → 每读完一段：POST /files → 全部读完 → 服务端转“待生成”
准备页
  → 勾选、星标：PATCH /selection；设置：PATCH /settings；导入歌：POST /song/import
  → 点“开始生成”：POST /generate → “上传中”
  → 上传队列（tus）→ 相册暂存 → 建视频资产 → POST /assets → 服务端逐段分析
  → 全部传完 → 排队中或生成中（成片页接手）
```

## 失败路径

| 失败 | 谁发现 | 怎样处理 |
|---|---|---|
| 某段读不出元数据或首帧 | 浏览器 | 报 `readFailed`，界面标“读取失败·重试”；重试成功再报一次 |
| HEVC 解不出首帧（Windows 无扩展） | 浏览器 | 元数据能读就算读成功，首帧显示灰块加文件名；悬停预览退回只显示首帧 |
| 超过 200 段、单段超 4 GiB、格式不支持 | 浏览器先拦，服务端再校验（`too_many_files`、`file_too_large`） | 提示原因，不进清单 |
| 刷新或关掉标签页 | 服务端按报到判定 | 导入中作废；上传中转上传中断；重新选择文件时按清单对上 |
| 上传断网 | tus-js-client | 自动重试，从服务端记下的偏移接着传；重试 3 次仍失败转上传中断 |
| 导入的歌超限或没有拍点 | 服务端（413、422、`unusable`） | 提示原因，配乐回到上一首 |
| 两个作品同时开始生成 | 服务端 | 上传都进行，生成排队 |

## 代码架构

| 层 | 新增或改动 |
|---|---|
| `web/src/videocut/lib/` | 读元数据与首帧的封装（调用选定的库）、名称规则的显示格式、按天分组 |
| `web/src/videocut/app/` | 补全 `useLocalImport`（读取队列、报读、刷新后对清单）、`useUpload`（交给上传队列、交资产 id）；`useSettings` 加比例模式与自定义文字 |
| `web/src/videocut/screens/start/` | M2-1 导入面板、M2-2 下一步、M1-1 作品卡片、M1-2 删除、M1-3 反馈，各替换自己的插槽 |
| `web/src/videocut/screens/prepare/` | M3-1 至 M3-4、M4-1 至 M4-5 |
| `web/src/feedback/` | 给“问题反馈”面板加一个从外部打开的入口（公共代码，按[分支规则](../development/videocut-center-branch.md)分类） |
| `web/src/photos/`、`internal/photos/` | tus 上传端点与网页切换（公共代码） |
| `internal/videocut/` | 新的项目与文件表、状态转换、名称规则、报到清扫、曲库目录；删掉对应的 501 路由 |
| `api/` | 见[接口变更](#接口变更) |

## 考虑过的替代方案

- **导入没读完也能生成**：服务端只传读完的段，没读完的跳过并提示。
  - 好处是成员不用等。
  - 落选：本机导入实测只要几秒，等待的代价很小；而没读完的段会被悄悄丢掉，还要改状态机和契约。产品经理与用户选了按状态机做（[决定](../decisions/2026-11-30-venus-start-prepare.md)）。
- **断点续传先传进用户空间，再用相册的“从 NAS 文件夹导入”复制进图库**：不用改相册。
  - 落选：20 GB 素材要多写一遍磁盘，还要清理中转文件。
- **用 WebCodecs 解首帧**：更快，还能在 Worker 里解。
  - 落选：局域网 HTTP 不是安全上下文，浏览器不提供。
- **手写 MP4/MOV 文件头解析**：不加依赖。
  - 落选：违反“不重复造轮子”；手写的二进制解析器还要配 fuzz 测试。
- **读元数据用哪个库**：mediainfo.js 与 mp4box.js 还没有实际比较，实施子票里先比较再选，结果写进研究文档。
- **导入的歌不限长度、只分析前 8 分钟**：符合 PRD“不限大小时长”。
  - 落选：成片只用主歌加副歌，长歌没有好处；截取要多做开发，结果也可能截掉副歌。

## 实施顺序

方案过审后，在功能 issue 下拆子票。建议顺序：

1. **契约**：按[接口变更](#接口变更)改契约与替身。后面各项都依赖它。
2. **本机导入**：读元数据库的比较与选定、读取队列、报读。
3. **项目与状态**：服务端的新表、状态转换、名称规则、报到清扫。
4. **开始页**：M2-1、M2-2、M1-1、M1-2、M1-3（含反馈面板的外部入口）。
5. **准备页的素材整理**：M3-1 至 M3-4。
6. **曲库与生成设置**：M4-1 至 M4-4，包括内置曲库的离线分析，以及三个风格预设的算法规则。
7. **相册的 tus 上传与开始生成**：相册端点、网页切换、M4-5。

第 2、3 项可以并行；第 7 项只依赖第 1 项，可以提前开始。

## 风险

- **元数据库读不准拍摄时区**：分天就和手机相册不一致。缓解：先在三套评测素材上比较，读不出时区的用文件修改时间，并在研究文档记下哪些机型有问题。
- **Windows 的 HEVC**：首帧和悬停预览可能都没有，准备页只剩灰块。缓解：元数据照读，至少能分天和勾选；内测前在 Windows 上实测，必要时提示测试者安装 HEVC 扩展。
- **改相册上传影响相册本身**：缓解：新旧端点并存，相册网页切换单独验证；相册原有的上传测试全部保留。
- **风格预设的效果说不清**：三个预设没有可量化的标准，验收只能靠素材主人判断。缓解：先定加权规则和评测方法再写代码，效果差就退回只留智能推荐和自定义（规格的[边界与失败](../specs/venus-start-prepare.md#边界与失败)）。
- **曲库的离线分析**：10 到 20 首都要人工核对高潮起点。缓解：先上 3 首固定的，其余陆续加。

## 关联

- 规格：[Venus 开始页与准备页](../specs/venus-start-prepare.md)、[Venus](../specs/venus.md)
- 决定：[2026-11-30](../decisions/2026-11-30-venus-start-prepare.md)
- 研究：[本机导入要多久](../research/venus-local-import.md)
- 技术设计：[剪辑中心](videocut-center.md#venus-改版的网页结构)、[配乐](videocut-music.md)
- ADR：[0019](../adr/0019-resume-uploads-over-tus-with-broker-held-files.md)、[0038](../adr/0038-keep-montage-media-in-the-photo-library.md)、[0041](../adr/0041-edit-venus-films-on-one-timeline-per-project.md)
- 代码：[`web/src/videocut/app/features.ts`](../../web/src/videocut/app/features.ts)、[`web/src/photos/api.ts`](../../web/src/photos/api.ts)、[`web/src/transfers/store.ts`](../../web/src/transfers/store.ts)、[`internal/transfersapi/uploads.go`](../../internal/transfersapi/uploads.go)、[`internal/videocut/protocol/handler.go`](../../internal/videocut/protocol/handler.go)
- Issue：[#709](https://github.com/zhongwater123/A-NAS/issues/709)
