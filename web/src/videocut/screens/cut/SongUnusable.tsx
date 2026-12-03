// 配乐不可用，请换一首 (#781): while the snapshot's song is unusable after
// generating was asked for, the film page's 生成中 says so and offers the
// prepare page's song choice. A song imported here is analysed before it
// can be used: the choice stays, saying so, until that song is ready or
// found unusable too. It shows nothing otherwise. Its place is the 生成中
// state's (M5-1, M5-2), which hosts it.
//
// Only this component knows the song being analysed came in place of an
// unusable one: the project does not say so. Shown again for another
// project, or after a reload, it shows nothing until that song is ready or
// unusable.
import { useState } from "react";

import type { Project } from "../../api/client";
import { messages } from "../../ui/messages";
import { MusicPicker, songChangeable, songChangeTime } from "../prepare/Settings";
import styles from "./cut.module.css";

export function SongUnusable({ work }: { work: Project }) {
  const changeable = songChangeable(work);
  // The project whose song this component found unusable.
  const [askedFor, setAskedFor] = useState(changeable ? work.id : undefined);
  if (changeable && askedFor !== work.id) setAskedFor(work.id);
  const analysing = askedFor === work.id && work.settings.song?.status === "analysing" && songChangeTime(work);
  if (!changeable && !analysing) return null;
  return (
    <section className={styles.songUnusable} aria-label={messages.songUnusable}>
      <p role="status">{analysing ? messages.newSongAnalysing : messages.songUnusable}</p>
      <MusicPicker work={work} />
    </section>
  );
}
