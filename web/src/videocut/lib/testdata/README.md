# localRead 的样例视频

`localRead.test.ts` 用真实的 mediainfo.js 读这两段，守住库给出的字段形状（`Recorded_Date`、`Rotation`、数字还是字符串）与 `metadataOf` 一致。都是 2 秒、32×16 的灰色画面，各 1–2 KB，用 FFmpeg 9.0 生成：

- `quarter-turn.mov`：像 iPhone 一样带 `com.apple.quicktime.creationdate`（`+1300`）和 90° 的旋转。
- `utc-only.mp4`：像大疆一样只有 UTC 的 `creation_time`，没有时区。

```bash
ffmpeg -f lavfi -i "color=c=gray:s=32x16:r=1:d=2" -c:v libx264 -preset ultrafast -crf 51 -pix_fmt yuv420p plain.mov
ffmpeg -display_rotation 90 -i plain.mov -c copy -metadata creation_time=2026-09-27T00:19:05Z -metadata "com.apple.quicktime.creationdate=2026-09-27T13:19:05+1300" -movflags +use_metadata_tags -f mov quarter-turn.mov
ffmpeg -f lavfi -i "color=c=gray:s=32x16:r=1:d=2" -c:v libx264 -preset ultrafast -crf 51 -pix_fmt yuv420p -metadata creation_time=2026-09-29T07:06:23Z utc-only.mp4
```
