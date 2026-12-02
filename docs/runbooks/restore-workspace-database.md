# 从每天的备份恢复共享工作区

状态：draft
更新时间：2026-12-02

## 目的

共享工作区的数据库 `workspace.db` 损坏，或一次误操作在版本与回收站里都挽回不了（例如回收站里的页面已被彻底删除）时，把它换回某一天的备份。成功后共享工作区窗口列出备份那天的页面与版本。

删掉的页面在回收站里 30 天内由上传者或管理员直接恢复，改坏的页面导出旧版本再上传，都不需要本手册（[规格](../specs/shared-workspace.md#页面与版本)）。

## 前提与风险

- 权限：NAS 上的 root。
- 目标：数据卷上的 `/srv/a-nas/data/workspace/`，属主 `a-nas-workspace`。备份在其中的 `backups/workspace-<UTC 日期>.db.gz`，每天一份，留最近 14 份。
- 风险：备份之后保存的版本、上传的页面与改的名字全部丢失；恢复期间共享工作区不可用（`503 workspace_unavailable`），成员的 agent 调用同样失败。
- 停止条件：`a-nas-check` 报数据卷不在、只读或不是预期的那块；gzip 解压校验失败；要恢复的那天没有备份；预检失败；停服务后状态既非 `inactive` 也非 `failed`（服务还开着数据库时移走它，会丢掉正在写的内容）。

## 步骤

1. 在设备仍提供服务时准备候选库。先运行 `a-nas-check` 核对数据卷，确认有一份解压库的空间并选择备份的 UTC 日期。按[交给 root 执行的命令](README.md#交给-root-执行的命令)，开发者用 `bash -n` 检查[预检脚本](../../scripts/prepare-workspace-restore.sh)，暂存为 `~anas-dev/prepare-workspace-restore-<提交>.sh`，交付提交号和 SHA-256。

   ```sh
   install -m 0700 ~anas-dev/'prepare-workspace-restore-<提交>.sh' /root/prepare-workspace-restore.sh
   printf '%s  /root/prepare-workspace-restore.sh\n' '<开发者给出的 SHA-256>' | sha256sum --check - || exit 1
   ```

   root 在同一个 shell 中执行以下三行，把示例日期换成所选备份。脚本以工作区账号解压，检查数据库完整性和共享页面表结构。错误退出时清走本轮生成的候选文件，现库仍在线。

   ```sh
   cd /srv/a-nas/data/workspace || exit 1
   stage=$(runuser -u a-nas-workspace -- bash -s -- 2026-11-26 < /root/prepare-workspace-restore.sh) || exit 1
   stat -c '%U %G %a %n' "$stage/workspace.db"
   ```

   - 完成标准：输出属主和组均为 `a-nas-workspace`、权限为 `600`，记下本轮绝对路径。失败时停在本步；若断电或强制终止导致暂存目录遗留，核对目录、文件和本轮记录后只清理遗留的候选库。备份的 UTC 日期指复制当天，恢复点是实际复制时刻。

2. 停服务。
   ```sh
   systemctl stop anas-workspace.service
   systemctl is-active anas-workspace.service
   ```
   - 预期：输出 `inactive`（`failed` 也表示服务已不在运行）。
   - 完成标准：服务已停。输出别的（`active`、`deactivating`、`activating` 等）时它还开着或正要打开数据库：停止，不做下一步。

3. 留下现在的数据库。只在服务的状态是 `inactive` 或 `failed` 时移动：
   ```sh
   state=$(systemctl is-active anas-workspace.service)
   case "$state" in inactive|failed) ;; *) echo "服务是 $state，停止恢复"; exit 1;; esac
   replaced="$stage/original"
   ws() { runuser -u a-nas-workspace -- "$@"; }
   ws mkdir -m 0700 -- "$replaced" || exit 1
   for f in workspace.db workspace.db-wal workspace.db-shm; do
     if [ -e "$f" ]; then ws mv -T -- "$f" "$replaced/$f" || exit 1; fi
   done
   ```
   - 完成标准：原文件已移入 `$stage/original`；任一移动失败，保持服务停止，把已经移走的文件逐个移回原位再启动。

4. 将已校验的库在同一数据卷内改名到运行位置。

   ```sh
   ws mv -T -- "$stage/workspace.db" workspace.db || exit 1
   ```
   - 完成标准：`stat -c '%U %G %a' workspace.db` 输出 `a-nas-workspace a-nas-workspace 600`。

5. 启动服务。
   ```sh
   systemctl start anas-workspace.service
   a-nas-check
   ```
   - 预期：服务 `active`；`a-nas-check` 不报共享工作区。
   - 完成标准：日志 `journalctl -u anas-workspace -n 20` 里没有打开数据库失败。

## 验证

- 在桌面打开共享工作区：页面列表与备份那天一致；打开一个页面，最新版本可以浏览、导出。
- 回收站里是备份那天回收站里的页面，删除日期不变，照常在删除 30 天后彻底删除。
- 成员的 agent 调用 `workspace_list_pages` 得到同样的列表；令牌在系统盘的 `control.db` 里，不受恢复影响。

## 回滚或恢复

- 结果不对时按第 2 步停服务并核对状态。以下目录和文件操作同第 3 步使用 `ws` 以工作区账号执行。在本轮 `$stage` 下新建私有目录，先把恢复后生成的 `workspace.db`、`workspace.db-wal`、`workspace.db-shm` 中存在的文件逐个移进去。将 `$stage/original` 中的原文件全部移回工作目录，核对属主与权限，再按第 5 步启动和验证。
- 确认恢复无误后，由管理员核对第 1 步记下的目录及其中的原库，决定保留到何时。

## 关联

- 规格：[共享工作区](../specs/shared-workspace.md)
- 技术设计：[共享工作区技术设计的“备份”](../architecture/shared-workspace.md#备份)
- 代码：`internal/workspace/backup.go`、`internal/sqlitedb/backup.go`
- ADR：[0040](../adr/0040-let-members-agents-edit-shared-pages-through-agent-tokens.md)
