# Venus 生成与编排的技术设计

状态：draft
更新时间：2026-12-04

行为见 [Venus 规格](../specs/venus.md)（作品状态机、编辑模型、分析、排队）与 PRD 3.1 编排规则。本文写 [#852](https://github.com/zhongwater123/A-NAS/issues/852) 怎么做：开始生成之后，从素材交齐到成片页拿到时间线这一段，以及围绕它的状态推进、失败与重试。用户定下的做法见[决定记录](../decisions/2026-12-04-venus-generate.md)。成片页怎样读和改时间线见[成片页技术设计](venus-cut.md)，这里不重复。

## 现状与前提

基线：`origin/feat/venus-cut` 的 `c951167a`（2026-12-04，已含 #719 与 #842 的契约）。

**已经有的**
- 作品状态机、排队与让位：素材交齐时转生成中或排队中（`app/venusassets.go` 的 `arrived`），生成中的作品被删时排队最久的接上（`db/venus.go` 的 `StartQueuedVenus`）。
- 规划授权：`POST /generate`、`/resume`、`/retry` 在 `protocol.PlanningRoutes` 里，anas-api 转发前登记。
- 歌：内置曲库（`app/venussongs.go`，`catalog.json` 带每首的结构）、导入歌的分析，成片区间 `domain.VenusSpan`（主歌起，到紧接的副歌止，切在重拍上）。
- 风格：`domain.VenusPlanning` 把风格换成规划的 `ask` 与 `chronological`。
- 首版的持久任务（[剪辑中心技术设计 · 持久任务](videocut-center.md#持久任务)）：`jobs`、`steps` 两张表，每步结果先落库，按 `input_key` 复用，可重试故障自动重试，等待不计次，可取消；规划经成员的 VNAS（[规划会话](videocut-planning-session.md)）。
- 契约（#842）：`VideoCutFailure`（步骤、原因、重试次数不设上限）、`VideoCutProgress.percent`（编排开始前不给）、`getVideoCutSongStructure`、`VideoCutTimeline`、`retryVideoCutProject`。

**缺的**
- 作品转成生成中以后，没有代码建任务，作品会一直停在生成中。
- `jobs.project_id` 的外键指向首版的 `projects`，挂不上 `venus_projects` 的作品。
- 首版的“歌曲”步骤读首版的 `songs` 表、按 90 秒的目标自己选段，读不到 Venus 的曲库，选段也不是 `VenusSpan`。
- 首版模板 `plan-v2.md` 一轮出两个方案，规则写“从节拍开头取”“高潮段一个画面尽量一个镜头”；首版 `fill` 一个槽可以拼几段、从关键帧前三分之一处取、只有结尾能放慢且最多 2.5 倍、高潮段合并卡位。都与 PRD 3.1 不同（见核心决策 3、4）。
- 失败不落库，`POST /retry` 与 `GET /song` 回答 501，时间线不落库。

**不再需要的**：#852 评论里的“服务端给出能不能换歌”“编排之前要有明确字段”“记下歌是换上来的”。PRD v0.5 之后，开始生成后成员不能再换歌，导入的歌不可用时服务端自动换回导入前选的那首并带 `song.replaced`（[开始页与准备页技术设计](venus-start-prepare.md)），#719 已实现。

## 核心决策

### 1. 编排是持久任务的一种

新加任务种类 `venus`，步骤表在 `steps()` 一处定义：

| 步骤 | 做什么 | 来自 |
|---|---|---|
| `analysis` | 等相册分析完；分析失败的段跳过并计数 | 首版，改：Venus 不停下等成员（见下） |
| `catalog` | 可用卡片的目录（废片不进） | 首版，不改 |
| `venus-song` | 歌的结构、成片区间、段落与卡位 | 新写，决策 2 |
| `pick` | 规划第一步：大纲 | 首版，换模板（决策 3） |
| `shots` | 规划第二步：每个画面的节拍 | 首版，换模板 |
| `arrange` | 填卡位、算候选、写时间线 | 新写，决策 4、5 |

只出一个方案（`plans = 1`），没有渲染与存回：导出另走成片页的导出任务。

**挂到 Venus 作品上**：迁移重建 `jobs`，加 `venus_project_id TEXT REFERENCES venus_projects(id) ON DELETE CASCADE`，`project_id` 改为可空，`CHECK` 两者恰有一个；`JobGrant` 按两者之一取 `grant_id`。迁移带 `Down`：删掉 `venus` 任务及其步骤、轮次与规划，再还原表结构。未选：给每个 Venus 作品在 `projects` 里造一行，首版的列表会冒出这些行，删除也要两边同步。

**什么时候建任务**：凡是把作品写成 `generating` 的地方，在同一个事务里建任务：素材交齐（`arrived`）、排队轮到（`StartQueuedVenus`）、重试回到生成（决策 6）。这样不会有“生成中却没有任务”的空档；启动时再核对一遍，补建漏掉的（服务在两步之间崩溃）。任务快照取作品的设置快照与勾选的、已交给作品的资产。

**删除作品**：先按首版的取消停掉任务，再删作品，任务与步骤随外键级联删除。

**任务结局翻译成作品状态**：

| 任务 | 作品 | `failure` |
|---|---|---|
| `queued`、`running`、`waiting` | 生成中 | — |
| `done`（时间线已写入） | 已完成 | — |
| 规划 3 轮没有交回（`plan_failed`） | 失败 | `generate`，`busy` |
| 可重试故障用完（Worker 退出、超时等） | 失败 | `generate`，`busy` |
| 成员没有开启 VNAS | 失败 | `generate`，`service_down` |
| 歌仍不可用（没有曲库可换） | 失败 | `generate`，`service_down` |
| 素材不足（PRD 3.1 第三档） | 失败 | `generate`，`too_few_assets` |
| 勾选的段全部分析失败 | 失败 | `analysis`，`corrupt_file` |

- 作品进入失败或已完成时让位：调 `StartQueuedVenus`。
- 失败原因与重试次数存在 `venus_projects`（新加 `failure_step`、`failure_reason`、`failure_retries`），跳过的段数存 `skipped`，读作品时给出。
- 分析：首版遇到分析失败停下等成员（`needs_input(analysis_failed)`）；Venus 按规格“单段失败自动重试，仍失败就跳过”，相册重试后仍失败的段从这次任务里去掉、计入 `skipped`。在相册里被删或进回收站的段同样跳过、计入 `skipped`，不像首版那样暂停等恢复；剩下的不够时按素材不足失败（[决定记录](../decisions/2026-12-04-venus-generate.md)第 10 项）。

**进度与估时**：见决策 7。

### 2. Venus 的歌这一步在 Go 里写

- 取结构：内置歌读曲库里的结构，导入歌读它的分析结果；用 `VenusSpan` 定起止。
- 切段落与卡位：区间内的每个 allin1 段落是一个段落；副歌每 1 小节一个卡位，其余每 2 小节一个，规则照首版 `algo/music.py` 的 `parts`（从段落开头数第 2、4…条小节线；最后一段从结尾往回数，最后一个镜头完整）。不到 1 秒的段落并入前一段。
- `GET /projects/{id}/song`（`getVideoCutSongStructure`）用同一个函数，生成中态据此画空段落块；`energy`、`beats` 从同一份结构取。
- 规划读到的音乐数据形状照首版（各段的起止、强度、卡位），Go 与 Python 两边的测试读同一份样例（`internal/videocut/domain/testdata/`）。
- 走到这一步时歌仍不可用（曲库没装或不合格，没有可换的歌），任务失败，原因 `service_down`。

### 3. Venus 的规划模板

- 新加 `ai/anas_videocut/prompts/venus-v1.md`，照 `plan-v3.md` 只出一版的写法；任务种类 `venus` 用它（规划发起方按领取回答里的模板名加载）。规则只在模板里（[`internal/videocut/AGENTS.md`](../../internal/videocut/AGENTS.md)）。
- 与 `plan-v2.md` 不同的规则：一个卡位放一个片段；片段从中间取；每个画面列出的节拍不少于它分到的卡位数，再多列两个备用；高潮段不合并卡位；星标素材的卡片标明“必须用”。
- 第二步的卡位分配（`algo/music.py` 的 `slotted`）加一个不合并的开关，Venus 打开，首版不变，第八版黄金比对不受影响。
- 风格仍经 `VenusPlanning` 进 `ask` 与 `chronological`。
- 验收：三套评测素材各出一条，人工对比（提示词改了，不在黄金比对之内）。

### 4. 填卡位在 Go 里写，生成与编辑共用

PRD 3.1 的模型和首版 `fill` 不同，不是改参数能对上的：

| | 首版 `fill` | Venus（PRD 3.1） |
|---|---|---|
| 一个卡位 | 片段不够长就接下一段，可能拼几段 | 只放一个片段 |
| 取段 | 关键帧放在镜头三分之一处 | 以片段中间为中心，前后各取卡位的一半，一边不够另一边补 |
| 不够长 | 只有最后一个镜头放慢，最多 2.5 倍 | 放慢填满，不设下限 |
| 高潮段 | 同一画面相连的卡位并成一个镜头 | 不合并 |
| 遮挡 | 取帧判断镜头边上有没有东西挡着 | 不要求 |

所以在 `internal/videocut/domain/` 写 Venus 的填卡位（纯函数），生成的 `arrange` 步骤与成片页的替换、删除补位、换序重灌都调它：编辑要在 1 秒内回答，留在 Go 里不用排计算 Worker（单实例，和相册分析共用），两份实现也不会对不上。

- **片段**：卡片里的一个节拍，起止照 `algo/cards.py` 的 `beat_spans`（从它的关键帧到下一个关键帧）；中心是起止的中间。取段不越过这张卡片的起止：卡片是一段连贯画面，这样镜头不会跨进别的场景或黑场；一边不够另一边补，卡片总长不够就放慢（[决定记录](../decisions/2026-12-04-venus-generate.md)第 8 项）。成片页 M7-2 拖动入点时仍按整段原片。[Venus 规格](../specs/venus.md)的“取段规则”还是旧写法（最慢 0.5 倍、入点按优先级），[成片页规格](../specs/venus-cut.md#与现有文档契约骨架不一致的地方)第 2 行已记下，按 PRD 改。
- **从首版搬过来的**：挑片段的先后（`order_of`：第二步列的节拍 → 同一张卡片的其他节拍 → 大纲给这个画面的其他卡片 → 拍摄时间相邻、画面最像的卡片）；同一原片最多连续 3 个镜头（`breaks_run`）；一个画面的几个镜头按拍摄先后排（`in_shooting_order`）。
- **PRD 3.1 的选片规则**：同一片段在片中只出现一次；相邻镜头尽量不同原片（偏好）；方向与成片比例不符的排后、居中裁切（`fitted`）；废片不进（目录已排除）；星标素材一定进片，规划没放进去时，换掉它所在画面里排得最后的一个镜头。
- **素材不足**（PRD 3.1）：可用片段总时长不到成片时长的一半或为 0，任务失败 `too_few_assets`；可用片段数少于卡位数的一半，照常生成，完成时在作品上标“素材较少”；卡位多于片段时允许同一原片的不同时刻。
- **镜头字段**：`beat`（`domain.BeatID`）、`assetId`、`from`、`to`、`speed`（片段比卡位短时小于 1）、`fitted`、`sourceDuration`、`takenAt`、`bars`，与契约 `VideoCutShot` 一致；`anchor` 生成时都是 `false`。
- 首版 `fill` 与第八版黄金比对原样保留，首版任务照旧用。

### 5. 候选：生成时每个卡位存 8 个

PRD 3.1：每个卡位 6 到 8 个，不含已在片中的同一片段与黑名单，方向不符的排后，同一原片的其他片段可以在；验收“候选 ≥6 张的卡位 ≥95%”。按下面的先后凑满 8 个，去重：

1. 决策 4 那份排好序的名单里没用上的片段；
2. 规划给这个画面写的 `query`，经相册的 `searchWindows`（首版二次编辑已用，`app/draftops.go` 的 `searchBeats`）按文字搜，窗口换算成覆盖它的片段；
3. 画面相似度：和这一镜片段的窗口向量均值最像的片段，向量照首版删除镜头的做法从相册读（`beatVectors`）。

- 每个候选按取段规则算好 `from`、`to`，和时间线一起存，删除补位直接取下一个，不再现算。
- 相册的检索不可用时跳过第 2 个来源，不让生成失败。
- 素材少的作品凑不满时照存，按验收线整体统计。

### 6. 失败与重试

`POST /projects/{id}/retry`（现在 501）按 `failure.step` 回去，`failure_retries` 加一，不设上限：

| 失败的步骤 | 重试 |
|---|---|
| `analysis` | 请相册重新分析失败的段（首版 `RetryAnalysis`），作品回到生成中，任务从分析步骤接着做 |
| `generate` | 作品回到生成中（或排队中），沿用同一个任务从停下的那一步接着做（首版 `Retry`），已完成的分析与规划不重做（PRD M5-3“重试不丢已分析结果，很快续上”）；规划的轮数重新计 |

- 成员没有开启 VNAS 时，重试前要先开启；页面提示文案、以及“开始生成时就检查 VNAS”另问建树与产品（[决定记录](../decisions/2026-12-04-venus-generate.md)第 7 项）。
- 上传不进失败：PRD 的状态表里失败只有“分析整体失败 / 生成失败”，上传重试不好时转上传中断（PRD 3.3 作品状态机）。[开始页与准备页技术设计](venus-start-prepare.md)已这样做，成员在传输中心取消一段也一样，#852 正文“开工时定”的那一问由此有了答案。所以 `failure.step` 只会是 `analysis` 或 `generate`，契约里的 `upload` 用不上，请建树确认后删。开始页卡片已按 `failure.reason` 显示原因（`screens/start/WorkCards.tsx`）。

### 7. 进度与估时照 PRD M5-1

**生成百分比**（`VideoCutProgress.percent`）：PRD 与契约都写“编排开始前显示‘—’，之后是已填卡位 / 总卡位”（[决定记录](../decisions/2026-12-04-venus-generate.md)第 9 项）。PRD 3.0 的编排是从歌的结构和片段库排出段落、卡位与镜头，PRD 写“生成等这首歌分析完再开始编排”，所以从 `pick` 步骤开始算编排开始：

- `pick` 开始前不给 `percent`，页面显示“—”；
- `pick` 开始到时间线写完是 0%，总卡位取 `venus-song` 的结果；
- `arrange` 写完时间线是 100%，作品随即转已完成。

规划由 VNAS 一轮给出全部镜头，填卡位由程序一次做完，所以百分比在规划的几分钟里停在 0%，然后直接到 100%；这几分钟由估时行告诉成员还要多久。

**估时**（`remainingSeconds`、`slow`）：PRD M5-1 要有，验收要测“比预计慢”（决定记录第 11 项）。现在读作品时没有算，`app/venus.go` 只填了上传、分析与跳过的计数。读作品时由服务端算，三段相加：

| 阶段 | 剩下的时间 |
|---|---|
| 上传 | 没传完的字节 ÷ 本作品已传的速度（按每段的 `asset_added_at` 与大小）；还没传完一段时不给估时 |
| 分析 | 没分析完的段数 × 每段的用时：本作品已分析完的段的平均；还没有就用本机最近几个 Venus 作品的；再没有就用默认值 |
| 生成 | 还没开始与正在跑的步骤（`venus-song` 到 `arrange`）的用时：本机最近几次 `venus` 任务各步的平均（`steps` 的起止时间）；还没有就用默认值；正在跑的步骤减去已经用掉的，不小于 0 |

- **每 30 秒刷新、不倒涨**：算出的值与上次给出的值都存在作品上；距上次不到 30 秒，给上次的值减去这段时间；到了 30 秒重算，新值大于上次的值减去这段时间时取后者。向上取整到分钟、最小“约 1 分钟”由页面做。
- **比预计慢**：第一次给出估时时记下它和当时的时间；从那时起用掉的时间超过它的 1.5 倍，`slow` 为 `true`，页面把估时换成“比预计慢，仍在处理”。
- 排队中不给估时（页面整行换成“排队中·上一条完成后自动开始”）；失败后重试从头重新估。
- 默认值（每段分析的用时、每步生成的用时）在实验 NAS 上用评测素材实测后写进[规格](../specs/venus.md)的默认规则，不在代码里猜。
- 分析用时要知道每段何时分析完：`venus_files` 加 `analysed_at`。

## 数据

- `jobs`：加 `venus_project_id`（决策 1）。
- `venus_projects`：加 `failure_step`、`failure_reason`、`failure_retries`、`skipped`、`few_assets`；估时加 `estimate_seconds`、`estimate_at`（上次给出的值与时间）、`estimate_first`、`estimate_started_at`（第一次的值与时间，判断“比预计慢”）。
- `venus_files`：加 `analysed_at`（决策 7）。
- `venus_timelines`：`project_id`（主键，外键 `venus_projects` 级联删除）、`revision`、`timeline_json`（段落、卡位、镜头，以及每个卡位的候选、黑名单与锚点）、`created_at`、`updated_at`。编排写入修订 1；读时间线、编辑与撤销重做的修订记录由成片页第 9a、9b 步加。
- 迁移都带 `Down`。

## 失败路径

| 情况 | 谁发现 | 怎样处理 |
|---|---|---|
| 相册分析未完成 | `analysis` 步骤 | 等待，不计次 |
| 单段分析失败 | `analysis` 步骤 | 相册重试后仍失败就跳过、计数 |
| 计算 Worker、相册暂时连不上 | 任意步骤 | 首版的可重试故障，3 次后失败 `busy` |
| VNAS 没开 | `pick` | 失败 `service_down` |
| 规划 3 轮没有交回 | `pick`、`shots` | 失败 `busy` |
| 服务在两步之间重启 | 启动时 | 首版：从第一个没完成的步骤接着做；补建漏建的任务 |
| 作品在生成中被删除 | 删除请求 | 先取消任务，再级联删除 |

## 代码架构

| 位置 | 内容 |
|---|---|
| `internal/videocut/db/schema.go`、`db/jobs.go`、`db/venus.go`、新 `db/venustimeline.go` | 迁移；任务挂 Venus 作品；失败与跳过；时间线表 |
| `internal/videocut/app/steps.go` | `venus` 种类的步骤表 |
| 新 `internal/videocut/app/venusjob.go` | 建任务、结局翻译、让位、`POST /retry` |
| 新 `internal/videocut/app/venusmusic.go` | 歌的步骤与 `GET /song` |
| 新 `internal/videocut/domain/venusfill.go`、`venuscandidates.go` | 填卡位、取段、候选（纯函数） |
| 新 `internal/videocut/app/venusestimate.go`，`app/venus.go` 的 `venusSummary` | 生成百分比与估时，读作品时填进 `progress` |
| `internal/videocut/protocol/handler.go` | `GET /song`、`POST /retry` 不再回 501 |
| `ai/anas_videocut/prompts/venus-v1.md`、`algo/music.py`、`ops/brief.py` | 模板、不合并的开关、星标 |
| `internal/videocut/domain/testdata/` | Go 与 Python 共读的样例 |

`venus.go`、`venusassets.go`、`db/venus.go` 与开始页卡片是建树负责的代码，改动在 PR 里单列，请他审。

## 考虑过的替代方案

- **编排写成任务之外的独立流程**：要重做断点续做、重试与取消，首版任务已经有了。
- **给 Python 的 `fill` 加 Venus 模式**：生成能少写一些，但成片页的编辑还要在 Go 里再写一遍同样的取段与补位，两份实现会对不上。
- **在 `projects` 里给 Venus 作品造影子行**：见决策 1。

## 实施顺序

提交都加在 `feat/venus-cut`（#837），描述写 `Closes #852`（[决定记录](../decisions/2026-12-04-venus-generate.md)第 1 项）。

| 顺序 | 子票 | 依赖 |
|---|---|---|
| G1 | 迁移、建任务、结局翻译、让位、失败落库、`POST /retry` | 无 |
| G2 | Venus 的歌、切卡位、`GET /song` | 无 |
| G3 | Venus 模板、`slotted` 不合并、星标、两边样例 | G2 |
| G4 | 填卡位、取段、素材不足、写时间线、生成百分比 | G1–G3 |
| G5 | 候选 | G4 |
| G6 | 段落名与{标签}（成片页 D5 定后） | G4 |
| G7 | 示例作品（#709 D7） | G4、导出 |
| G8 | 估时与“比预计慢”，实测默认值写进规格 | G1、G4 |

12-06 检查点要导出线在真数据上跑通，所以先做 G1–G4，不带候选也能出时间线、接上导出（成片页第 9a、11 步）；G5 之后补。G8 做完之前生成中显示没有估时的样子（契约允许缺省）。

## 风险

- **时间**：离 12-06 检查点两天，G1–G4 都要写完并在实验 NAS 上跑一次真规划。应对：先最小链路；进度落后时在 #852 说明。
- **规划质量**：模板改了，质量只能人工看。应对：三套评测素材各出一条对比，差就调模板。
- **VNAS 不可用**：规划在成员的 VNAS 里跑，内测账号没开 VNAS 就生成不了。应对：开工前在实验 NAS 上确认测试账号都开了；“开始时就检查”另问。
- **候选不够**：素材少时凑不满 6 个。应对：三个来源，按验收线统计；不够就加大第 2、3 个来源的取数。
- **估时不准**：规划在 VNAS 里跑，几分钟到十几分钟不等，首次估得太短就很快显示“比预计慢”。应对：默认值用评测素材实测，有了本机的历史就按历史算。
- **重建任务表**：实验 NAS 上已有首版任务的数据。应对：迁移在开发机上带首版数据测 Up 与 Down。

## 关联

- 规格：[Venus](../specs/venus.md)、[Venus 成片页](../specs/venus-cut.md)、[开始页与准备页](../specs/venus-start-prepare.md)
- 技术设计：[成片页](venus-cut.md)、[开始页与准备页](venus-start-prepare.md)、[剪辑中心](videocut-center.md)、[规划会话](videocut-planning-session.md)
- 决定记录：[2026-12-04 Venus 生成与编排](../decisions/2026-12-04-venus-generate.md)
- ADR：[0038](../adr/0038-keep-montage-media-in-the-photo-library.md)、[0041](../adr/0041-edit-venus-films-on-one-timeline-per-project.md)
- Issue：[#852](https://github.com/zhongwater123/A-NAS/issues/852)、[#836](https://github.com/zhongwater123/A-NAS/issues/836)、[#709](https://github.com/zhongwater123/A-NAS/issues/709)
- 代码：[`internal/videocut/`](../../internal/videocut/)、[`ai/anas_videocut/`](../../ai/anas_videocut/)
