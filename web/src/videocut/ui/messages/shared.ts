// Sentences more than one page says, and the shell's own.
export const shared = {
  // The transfer center's name for Venus's uploads (#780).
  uploadLabel: "剪辑 · 素材",
  noLibrary: "没有找到你的个人图库",
  uploadCanceled: "素材的上传已取消",
  uploadFailed: "素材没能传进相册",
  title: "剪辑中心",
  back: "返回",
  download: "下载",
  workGone: "作品已不存在",
  loadFailed: "没能读取作品",
  windowTooSmall: "请放大窗口",
  busy: "上一步还在处理",
  readOnly: "导出中，暂不能修改",
  sampleReadOnly: "示例作品不能修改",
  retry: "重试",
  cancel: "取消",
  loading: "正在读取…",
  tooManyRetries: "多次失败，请联系我们",
  uploadInterrupted: "上传中断，重新选择文件继续",
  queued: "排队中 · 上一条完成后自动开始",
  // The days of a trip (lib/days.ts, the prepare page's days). The server
  // names projects in the same words (domain.VenusName): change both.
  unknownDay: "未知日期",
  dayCount: (n: number) => `${n}天`,
  dayRange: (first: string, last: string) => `${first}至${last}`,
  failure: {
    network: "网络中断",
    corrupt_file: "文件损坏",
    busy: "服务繁忙",
    too_few_assets: "素材不足",
    song_unusable: "配乐不可用",
  },
} as const;
