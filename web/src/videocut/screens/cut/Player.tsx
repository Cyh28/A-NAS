// 播放器 (M6-1): the picture as large as the room left allows, the shot
// playing under it, and the transport row. Playing the film is the page's
// player's (app/player.ts); this renders the song and the two pictures it
// plays, and the buttons.
import { Maximize, Pause, Play } from "lucide-react";
import { type CSSProperties, type RefObject, useRef, useSyncExternalStore } from "react";

import { useCut } from "../../app/cutStore";
import { useTimeline } from "../../app/features";
import { shotAt, usePlayer, usePlayerMedia, usePlayerView } from "../../app/player";
import { clock, timecode } from "../../lib/time";
import { messages } from "../../ui/messages";
import layout from "../layout.module.css";
import styles from "./player.module.css";

// ratioOf is an aspect as the catalog names it (16:9, 9:16) as a number; the
// picture is 16:9 when the name is not one.
function ratioOf(aspect: string): number {
  const [width, height] = aspect.split(":").map(Number);
  return width > 0 && height > 0 ? width / height : 16 / 9;
}

export function Player({ workId, aspect }: { workId: string; aspect: string }) {
  const player = useRef<HTMLElement>(null);
  const { audio, pictures } = usePlayerMedia(workId);
  const view = usePlayerView();
  const { toggle } = usePlayer(workId);
  const length = useTimeline(workId, false).data?.duration ?? 0;
  const [first, second] = pictures;
  return (
    <section ref={player} className={styles.player} aria-label={messages.player}>
      <div className={styles.stage}>
        <div className={styles.screen} style={{ "--aspect": ratioOf(aspect) } as CSSProperties}>
          <video ref={first} className={styles.picture} data-front={view.front === 0} muted playsInline />
          <video ref={second} className={styles.picture} data-front={view.front === 1} muted playsInline />
          {!view.picture && <div className={styles.loading}>{messages.pictureLoading}</div>}
          <PlayingShot workId={workId} />
        </div>
      </div>
      <audio ref={audio} preload="auto" />
      <div className={styles.transport}>
        <button
          type="button"
          className={styles.button}
          aria-label={view.playing ? messages.pause : messages.play}
          onClick={toggle}
        >
          {view.playing ? <Pause size={16} /> : <Play size={16} />}
        </button>
        <span className={styles.time}>
          <Timecode />
          <span className={layout.wideOnly}>{` / ${clock(length)}`}</span>
        </span>
        <span className={styles.spacer} />
        <span className={styles.tag}>{messages.previewTag}</span>
        <span className={`${styles.tag} ${layout.wideOnly}`}>{aspect}</span>
        <span className={layout.wideOnly}>
          <FullScreen target={player} />
        </span>
      </div>
    </section>
  );
}

// Timecode redraws when the tenth of a second shown changes.
function Timecode() {
  const text = useCut((state) => timecode(state.playhead));
  return <output aria-label={messages.playhead}>{text}</output>;
}

// PlayingShot is 段落 · 镜头 N in the picture's lower left, redrawn only
// when the playhead reaches another shot.
function PlayingShot({ workId }: { workId: string }) {
  const timeline = useTimeline(workId, false).data;
  const shot = useCut((state) => shotAt(timeline?.shots, state.playhead));
  if (!shot) return null;
  const part = timeline?.parts.find((p) => p.index === shot.part);
  return <span className={styles.playingShot}>{messages.playingShot(part?.label ?? "", shot.slot)}</span>;
}

const onFullScreenChange = (changed: () => void) => {
  document.addEventListener("fullscreenchange", changed);
  return () => document.removeEventListener("fullscreenchange", changed);
};

// FullScreen puts the player, its transport row with it, over the screen,
// and takes it back.
function FullScreen({ target }: { target: RefObject<HTMLElement | null> }) {
  const full = useSyncExternalStore(onFullScreenChange, () => !!document.fullscreenElement);
  const turn = () => {
    const done = full ? document.exitFullscreen() : target.current?.requestFullscreen();
    void done?.catch(() => undefined);
  };
  return (
    <button
      type="button"
      className={styles.button}
      aria-label={messages.fullScreen}
      aria-pressed={full}
      title={messages.fullScreen}
      onClick={turn}
    >
      <Maximize size={16} />
    </button>
  );
}
