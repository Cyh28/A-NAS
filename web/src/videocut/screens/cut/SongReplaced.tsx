// 导入的歌识别不到节拍，已改用「歌名」 (PRD v0.5 3.4, M4-1): an imported song
// found unusable after generating was asked for is replaced by the server
// with the catalog's song chosen before it, and the project goes on. While
// the film is being made the film page says so in one magenta line, with
// the song now used; it shows nothing otherwise. Its place is the 生成中
// state's (M5-1, M5-2), which hosts it.
import type { Project } from "../../api/client";
import { cutModeOf } from "../../lib/pages";
import { messages } from "../../ui/messages";
import styles from "./cut.module.css";

export function SongReplaced({ work }: { work: Project }) {
  const song = work.settings.song;
  if (!song?.replaced || cutModeOf(work.state) !== "generating") return null;
  return (
    <p role="status" className={styles.songReplaced}>
      {messages.songReplaced(song.title)}
    </p>
  );
}
