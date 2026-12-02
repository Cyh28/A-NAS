// 配乐不可用，请换一首 (#781): while the snapshot's song is unusable after
// generating was asked for, the film page's 生成中 says so and offers the
// prepare page's song choice. A song imported here is analysed before it
// can be used: the choice stays, saying so, until that song is ready or
// found unusable too. It shows nothing otherwise. Its place is the 生成中
// state's (M5-1, M5-2), which hosts it.
import { useState } from "react";

import type { Project } from "../../api/client";
import { messages } from "../../ui/messages";
import { MusicPicker, songChangeable } from "../prepare/Settings";
import styles from "./cut.module.css";

export function SongUnusable({ work }: { work: Project }) {
  const changeable = songChangeable(work);
  const [asked, setAsked] = useState(changeable);
  if (changeable && !asked) setAsked(true);
  const analysing =
    asked &&
    work.settings.song?.status === "analysing" &&
    (work.state === "uploading" || work.state === "queued" || work.state === "generating");
  if (!changeable && !analysing) return null;
  return (
    <section className={styles.songUnusable} aria-label={messages.songUnusable}>
      <p role="status">{analysing ? messages.newSongAnalysing : messages.songUnusable}</p>
      <MusicPicker work={work} />
    </section>
  );
}
