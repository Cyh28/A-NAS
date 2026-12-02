// 配乐不可用，请换一首 (#781): while the snapshot's song is unusable after
// generating was asked for, the film page's 生成中 says so and offers the
// prepare page's song choice. It shows nothing otherwise. Its place is the
// 生成中 state's (M5-1, M5-2), which hosts it.
import type { Project } from "../../api/client";
import { messages } from "../../ui/messages";
import { MusicPicker, songChangeable } from "../prepare/Settings";
import styles from "./cut.module.css";

export function SongUnusable({ work }: { work: Project }) {
  if (!songChangeable(work)) return null;
  return (
    <section className={styles.songUnusable} aria-label={messages.songUnusable}>
      <p role="status">{messages.songUnusable}</p>
      <MusicPicker work={work} />
    </section>
  );
}
