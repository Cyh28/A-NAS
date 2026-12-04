// The film page (M5–M9).
export const cut = {
  inspector: "检查器",
  // The inspector's head while the film is made, under 1200 wide (PRD M6-6;
  // PRD and the prototype call the panel M5-2 生成设置). Wider, M5-2 says it.
  makingInspector: "生成设置",
  playhead: "播放头",
  shot: (slot: number) => `镜头 ${slot}`,
  shotsAfterGenerating: "生成完成后出现",
  // The top bar: the film's length after its name, once it is made (M6-6),
  // and the line under it while the network is down (PRD A.2).
  filmLength: (length: string) => `· ${length}`,
  offline: "网络中断，请重试",
  // The player (M6-1): the transport row, the shot under the picture, and
  // a shot whose video has not loaded, or failed to in 10 seconds.
  player: "播放器",
  play: "播放",
  pause: "暂停",
  fullScreen: "全屏",
  pictureLoading: "加载中",
  pictureFailed: "这段画面加载失败",
  // A toast: the song could not be played, and the film paused (the user's default of 12-04).
  songFailed: "音乐播放失败",
  playingShot: (part: string, slot: number) => `${part} · 镜头 ${slot}`,
  // The shot track (M6-2) and the music track (M6-4).
  shotTrack: "镜头轨",
  shotCount: (n: number) => `${n} 个镜头`,
  musicTrack: "音乐",
  slow: "比预计慢，仍在处理",
  // 生成中 (M5-1), in magenta, for an upload interrupted that wants its files
  // chosen again (PRD A.2): not a banner.
  uploadInterrupted: "上传中断·重新选择文件继续",
  generated: "生成完成",
  skipped: (count: number) => `${count} 段无法分析，已跳过`,
  pickShotFirst: "先在时间轴上点一个镜头",
  // 生成中 once the server put the song before in place of an unusable
  // imported one (PRD v0.5 3.4).
  songReplaced: (title: string) => `导入的歌识别不到节拍，已改用「${title}」`,
  notMade: "成片生成后才能修改",
  status: { generating: "生成中", failed: "生成失败" },
  undone: "已撤销",
  undo: "撤销",
  thisShot: "分镜",
  candidates: "候选片段",
  candidate: (n: number) => `候选 ${n}`,
  // No candidate left, as the prototype writes it: 搜索 is a link to 助手.
  noCandidates: { before: "没有更多候选，试试", search: "搜索", after: "或添加素材" },
  candidatesFailed: "没能读取候选片段",
  bars: (n: number) => `${n} 小节`,
  // The inspector's tabs (M8-1); 分镜 is thisShot. Under 1200 wide its head
  // has the tab's name and 收起; 处理中 shows there after a second (M7).
  assistant: "助手",
  collapse: "收起",
  processing: "处理中",
  exportProgress: "导出进度",
  // A toast that always offers the download: a browser may block it without a word (M9-1).
  exported: (size?: string) => `已导出，正在下载到浏览器默认位置 · 1080p${size ? ` · ${size}` : ""}`,
  downloadHere: "点此下载",
  exportFailed: "导出失败",
  // What an edit says when done, word for word as PRD A.3; an in point moved
  // says nothing (A.3 has no line for it).
  done: {
    replace: (slot: number) => `已替换镜头 ${slot}`,
    remove: () => "已删除，补入下一候选",
    reorder_parts: () => "已调整段落顺序，镜头按新段落的卡位重排",
    place: (slot: number) => `新素材已放进镜头 ${slot}`,
  },
} as const;
