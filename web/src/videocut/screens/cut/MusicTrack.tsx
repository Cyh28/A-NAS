// 音乐轴 (M6-4): the whole film's song, its parts' bounds and the playhead;
// it cannot be clicked. While the film is being made it is drawn from the
// song, with no playhead: nothing plays yet.
import { useCut } from "../../app/cutStore";
import { useSongStructure, useTimeline } from "../../app/features";
import { messages } from "../../ui/messages";
import styles from "./tracks.module.css";

const percent = (t: number, length: number) => `${length > 0 ? (t / length) * 100 : 0}%`;

// The grey area is the song's loudness (energy, 0–1), one sample every
// energyStep seconds of the film from its start: each sample is placed at
// its own time on the film's axis, as the parts' bounds and the playhead
// are, not spread evenly over the track. The song's structure is read on
// the made film too, for the area; while it has none, nor a step, the
// track is drawn without it.
export function MusicTrack({ workId, making }: { workId: string; making: boolean }) {
  const song = useSongStructure(workId);
  const timeline = useTimeline(workId, false);
  const parts = (making ? song.data?.parts : timeline.data?.parts) ?? [];
  const length = (making ? undefined : timeline.data?.duration) ?? parts.at(-1)?.end ?? 0;
  const energy = song.data?.energy;
  const step = song.data?.energyStep;
  return (
    <section className={styles.music} aria-label={messages.musicTrack}>
      <span className={styles.musicLabel} aria-hidden>
        {messages.musicTrack}
      </span>
      <div className={styles.axis}>
        {energy && energy.length > 1 && step && length > 0 && (
          <svg className={styles.energy} viewBox={`0 0 ${length} 1`} preserveAspectRatio="none" aria-hidden data-energy>
            <polygon
              points={["0,1", ...energy.map((e, i) => `${i * step},${1 - e}`), `${(energy.length - 1) * step},1`].join(
                " ",
              )}
            />
          </svg>
        )}
        {parts.slice(1).map((part) => (
          <span key={part.index} className={styles.boundary} style={{ left: percent(part.start, length) }} data-bound />
        ))}
        {!making && <Playhead length={length} />}
      </div>
    </section>
  );
}

function Playhead({ length }: { length: number }) {
  const left = useCut((state) => percent(Math.min(state.playhead, length), length));
  return <span className={styles.musicPlayhead} style={{ left }} data-playhead aria-hidden />;
}
