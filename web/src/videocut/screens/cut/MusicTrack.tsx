// 音乐轴 (M6-4): the song's loudness as a grey area, and the parts' bounds;
// it cannot be clicked. While the film is being made it is its own row,
// the whole song, with no playhead: nothing plays yet. Once the film is
// made it is the top of the shot track's columns, the part showing only
// (MusicCell), so one playhead runs down the music, the band and the card
// at the same moment, however long the cards and however the row scrolls
// (the user's choice A of 12-06, #846 C5). The parts' overview keeps its
// own small playhead over the whole film.
import { useSongStructure } from "../../app/features";
import { messages } from "../../ui/messages";
import styles from "./tracks.module.css";

const percent = (t: number, length: number) => `${length > 0 ? (t / length) * 100 : 0}%`;

/**
 * energyArea is the song's loudness (0–1, one sample every step seconds of
 * the film from its start) as the points of a polygon in the film's
 * seconds, closed along the bottom: each sample at its own time, never
 * spread evenly over the track. Without two samples or a step there is
 * none.
 */
export function energyArea(energy: readonly number[] | undefined, step: number | undefined): string | null {
  if (!energy || energy.length < 2 || !step) return null;
  return ["0,1", ...energy.map((e, i) => `${i * step},${1 - e}`), `${(energy.length - 1) * step},1`].join(" ");
}

/** The loudness between from and to seconds of the film, as wide as what holds it. */
export function Energy({ area, from, to }: { area: string; from: number; to: number }) {
  return (
    <svg
      className={styles.energy}
      viewBox={`${from} 0 ${Math.max(to - from, 0)} 1`}
      preserveAspectRatio="none"
      aria-hidden
      data-energy
    >
      <polygon points={area} />
    </svg>
  );
}

export function MusicTrack({ workId, making }: { workId: string; making: boolean }) {
  const song = useSongStructure(workId, making);
  if (!making) return null;
  const parts = song.data?.parts ?? [];
  const length = parts.at(-1)?.end ?? 0;
  const area = energyArea(song.data?.energy, song.data?.energyStep);
  return (
    <section className={styles.music} aria-label={messages.musicTrack}>
      <span className={styles.musicLabel} aria-hidden>
        {messages.musicTrack}
      </span>
      <div className={styles.axis}>
        {area && length > 0 && <Energy area={area} from={0} to={length} />}
        {parts.slice(1).map((part) => (
          <span key={part.index} className={styles.boundary} style={{ left: percent(part.start, length) }} data-bound />
        ))}
      </div>
    </section>
  );
}
