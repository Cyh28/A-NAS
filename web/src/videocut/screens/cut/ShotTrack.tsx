// 镜头轨 (M6-2): the shot cards of the part showing, as wide as their slots
// are long and no narrower than 48 px; a band over them for the beats and
// the orange playhead, which the member drags. A click on a card selects
// it (the player follows the selection to its start); the card again, or
// the blank between, takes the selection away. While the film plays into
// another part, the player turns the track to it (app/player.ts), and the
// card playing is kept in sight (useFollowPlaying).
import type { PointerEvent as ReactPointerEvent } from "react";
import { useEffect, useRef } from "react";

import type { Shot } from "../../api/client";
import { select, useCut, useCutStore } from "../../app/cutStore";
import { useTimeline } from "../../app/features";
import { frameURL } from "../../app/media";
import { shotAt, usePlayerView } from "../../app/player";
import { clock, duration } from "../../lib/time";
import { messages } from "../../ui/messages";
import styles from "./tracks.module.css";

// A drag stops just short of the part's end, so the playhead stays in it.
const SHORT_OF_END = 0.001;

// fractionIn is how far into shot the playhead is (0–1), or null when it is
// in another shot; the film's end is the last shot's.
const fractionIn = (shot: Shot, t: number, last: boolean): number | null =>
  t >= shot.start && (t < shot.end || (last && t <= shot.end)) ? (t - shot.start) / (shot.end - shot.start) : null;

/**
 * beats are the song's beats in seconds into the film, for the ticks on the
 * band: the contract has none yet (#842 adds VideoCutSongStructure.beats),
 * and the band is drawn without them.
 */
export function ShotTrack({ workId, beats }: { workId: string; beats?: readonly number[] }) {
  const store = useCutStore();
  const timeline = useTimeline(workId, false).data;
  const activePart = useCut((state) => state.activePart);
  const selected = useCut((state) => state.selectedSlot);
  // While an edit is made, the cards cannot be clicked (M7); while the film
  // exports nothing in the track can be, nor the playhead dragged (M9-2).
  // The playhead still moves as the film plays.
  const exporting = useCut((state) => state.mode === "exporting");
  const busy = useCut((state) => state.busy);
  const locked = exporting || busy;
  const row = useFollowPlaying(timeline?.shots);
  // The drag going on, ended when the track goes (the film made again) or the
  // film starts exporting under it: neither lets go of the pointer, and
  // dragging left true would keep the next drag from pausing the film.
  const dragEnd = useRef<(() => void) | null>(null);
  useEffect(() => () => dragEnd.current?.(), []);
  useEffect(() => {
    if (exporting) dragEnd.current?.();
  }, [exporting]);
  const part = timeline?.parts.find((p) => p.index === activePart) ?? timeline?.parts[0];
  if (!timeline || !part) return null;
  const shots = timeline.shots.filter((shot) => shot.part === part.index);
  const lastSlot = timeline.shots.at(-1)?.slot;

  // timeAt is the time in the part under a point of the row: the column the
  // point is over, or the nearest one.
  const timeAt = (x: number): number | undefined => {
    const columns = Array.from(row.current?.querySelectorAll<HTMLElement>("[data-slot]") ?? []);
    for (const [i, column] of columns.entries()) {
      const box = column.getBoundingClientRect();
      if (x >= box.right && i < columns.length - 1) continue;
      const shot = shots.find((s) => String(s.slot) === column.dataset.slot);
      if (!shot) return undefined;
      const into = box.width > 0 ? Math.min(Math.max((x - box.left) / box.width, 0), 1) : 0;
      return shot.start + into * (shot.end - shot.start);
    }
    return undefined;
  };

  // A press on the blank between the cards takes the selection away; with
  // the keys, Esc does (app/shortcuts.ts). A press on the band or the
  // playhead drags the playhead: the film pauses, and the playhead stays
  // where it is let go. The selection stays.
  const press = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (exporting) return;
    if (event.target === event.currentTarget) {
      if (!locked) store.set(select(null));
      return;
    }
    if (!(event.target instanceof Element) || !event.target.closest("[data-drag]")) return;
    event.preventDefault();
    // The player pauses when dragging starts: the blocks of the page do not call one another.
    store.set({ dragging: true });
    const to = (x: number) => {
      const t = timeAt(x);
      if (t !== undefined) store.set({ playhead: Math.min(t, part.end - SHORT_OF_END) });
    };
    to(event.clientX);
    const element = event.currentTarget;
    element.setPointerCapture(event.pointerId);
    const move = (moved: PointerEvent) => to(moved.clientX);
    const end = () => {
      dragEnd.current = null;
      store.set({ dragging: false });
      element.removeEventListener("pointermove", move);
      element.removeEventListener("pointerup", end);
      element.removeEventListener("pointercancel", end);
    };
    dragEnd.current = end;
    element.addEventListener("pointermove", move);
    element.addEventListener("pointerup", end);
    element.addEventListener("pointercancel", end);
  };

  return (
    <section className={styles.shotTrack} aria-label={messages.shotTrack} data-exporting={exporting}>
      <p className={styles.tools}>
        <span className={styles.partName}>{part.label}</span>
        <span>{`${clock(part.start)}–${clock(part.end)}`}</span>
        <span>{messages.shotCount(shots.length)}</span>
      </p>
      <div ref={row} className={styles.cards} onPointerDown={press}>
        {shots.map((shot) => (
          <div
            key={shot.slot}
            className={styles.column}
            style={{ flexGrow: shot.end - shot.start }}
            data-slot={shot.slot}
          >
            <div className={styles.band} data-drag>
              {beats
                ?.filter((beat) => beat >= shot.start && beat < shot.end)
                .map((beat) => (
                  <span
                    key={beat}
                    className={styles.tick}
                    data-beat={beat}
                    style={{ left: `${((beat - shot.start) / (shot.end - shot.start)) * 100}%` }}
                  />
                ))}
            </div>
            <button
              type="button"
              className={styles.card}
              aria-label={messages.shot(shot.slot)}
              aria-pressed={selected === shot.slot}
              disabled={locked}
              // The space bar on a card plays and pauses, as anywhere on the
              // page, and does not click it (app/shortcuts.ts; the product
              // manager's decision of 12-04).
              onClick={() => store.set(select(selected === shot.slot ? null : shot.slot))}
            >
              <img className={styles.frame} src={frameURL(workId, shot.assetId, shot.from)} alt="" loading="lazy" />
              <span className={styles.index}>{shot.slot}</span>
              <span className={styles.length}>{duration(shot.end - shot.start)}</span>
            </button>
            <Playhead shot={shot} last={shot.slot === lastSlot} />
          </div>
        ))}
      </div>
    </section>
  );
}

// useFollowPlaying keeps the card playing in sight (the product manager's
// decision of 12-04; the rule is the user's default): while the film plays
// on into the next card, and that card is not wholly in the row's view, the
// row scrolls it to its left edge. A pause, a drag (it pauses), a card or a
// part clicked (a jump, not the next card) scroll nothing. It answers the
// row of cards to put the ref on.
function useFollowPlaying(shots: readonly Shot[] | undefined) {
  const row = useRef<HTMLDivElement>(null);
  const playing = usePlayerView().playing;
  const current = useCut((state) => shotAt(shots, state.playhead)?.slot);
  const before = useRef<number | undefined>(undefined);
  useEffect(() => {
    const last = before.current;
    before.current = current;
    if (!playing || !shots || last === undefined || current === undefined) return;
    if (shots[shots.findIndex((shot) => shot.slot === last) + 1]?.slot !== current) return;
    const view = row.current;
    const column = view?.querySelector<HTMLElement>(`[data-slot="${current}"]`);
    if (!view || !column) return;
    const shown = view.getBoundingClientRect();
    const box = column.getBoundingClientRect();
    if (box.left >= shown.left && box.right <= shown.right) return;
    view.scrollLeft += box.left - shown.left;
  }, [shots, playing, current]);
  return row;
}

// Playhead is the orange line in the shot it is in: only that column
// redraws as the film plays.
function Playhead({ shot, last }: { shot: Shot; last: boolean }) {
  const at = useCut((state) => fractionIn(shot, state.playhead, last));
  if (at === null) return null;
  return <span className={styles.playhead} style={{ left: `${at * 100}%` }} data-drag data-playhead aria-hidden />;
}
