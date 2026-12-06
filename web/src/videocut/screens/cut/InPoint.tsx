// 调整入点 (M7-2): the whole video the shot comes from as a bar, as long as
// the video is, and an orange window as long as the slot over the part the
// shot plays. Dragging the window, or pressing the bar anywhere, moves where
// the shot starts in its video; let go, the shot is made so (useEditor's
// setInPoint), and the preview plays again from the shot's start. A press on
// the window let go without moving changes nothing. The keys move it a tenth
// of a second, with Shift or PageUp/PageDown a second; Home and End go to
// the ends. A video shorter than its slot is slowed to fill it: the window
// fills the bar and does not move (PRD 3.1). An in point moved says nothing
// (PRD A.3, the prototype's moveIn).
//
// The bar is radix's Slider with the window as its thumb: the thumb is kept
// within the track, its centre moving by the track less its own width, so a
// window as wide as the slot starts at from / source of the bar.
import { Slider } from "radix-ui";
import { type CSSProperties, type PointerEvent, useRef, useState } from "react";

import type { Shot } from "../../api/client";
import { useEditor } from "../../app/editor";
import { clock, timecode } from "../../lib/time";
import { useActionLock } from "../../ui/lock";
import { messages } from "../../ui/messages";
import styles from "./cut.module.css";

const tenths = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 });

// Where a drag or a key lands, in seconds; Shift or PageUp/PageDown take ten.
const STEP = 0.1;

// How far, in CSS pixels, a pressed pointer goes before it drags. radix takes
// the in point from where the pointer is on the whole bar, so the first move
// of a press on the window would put the window under it by that rule: a
// hand's tremor or a touchpad tap, even a move to the same point, would move
// the in point by up to the slot and commit it (#925 review).
const DEAD_ZONE = 3;

export function InPoint({ workId, shot }: { workId: string; shot: Shot }) {
  const editor = useEditor(workId);
  const locked = useActionLock();
  // The in point while the window is dragged, before it is let go.
  const [draft, setDraft] = useState<number | null>(null);
  // Where the pointer was pressed, until it is let go, and whether it has
  // gone past the dead zone since.
  const press = useRef<{ x: number; dragging: boolean } | null>(null);
  const length = shot.end - shot.start;
  const source = shot.sourceDuration;
  const slowed = source < length;
  const latest = Math.max(0, source - length);
  const from = draft ?? shot.from;
  // A video no longer than the slot leaves the window nowhere to go.
  const full = latest <= 0;

  // The window stays where it was let go until the answer comes, then
  // follows the timeline (as it moved, or back, if refused). The slider
  // commits only a value other than the one it was pressed at.
  const commit = async ([to]: number[]) => {
    setDraft(to);
    await editor.setInPoint(shot.slot, to);
    setDraft(null);
  };

  // radix moves the thumb for any button: only the main one moves it here
  // (a right press opens the menu). A press while an edit is answered is
  // radix's to ignore and not one to be let go.
  const pressed = (event: PointerEvent) => {
    if (event.button !== 0) return event.preventDefault();
    if (!locked) press.current = { x: event.clientX, dragging: false };
  };
  // A move inside the dead zone is not radix's to hear: preventDefault stops
  // its composed handler.
  const moved = (event: PointerEvent) => {
    const at = press.current;
    if (!at || at.dragging) return;
    if (Math.abs(event.clientX - at.x) < DEAD_ZONE) event.preventDefault();
    else at.dragging = true;
  };
  // A let-go that commits sets the draft again after this; one that does
  // not (back where it was pressed) leaves the timeline's. Only a press that
  // began here: a click on the locked bar leaves the window where it was let
  // go until the edit is answered.
  const released = () => {
    if (!press.current) return;
    press.current = null;
    setDraft(null);
  };

  return (
    <section className={styles.inPoint} aria-label={messages.inPoint}>
      <p className={styles.inPointHead}>
        <span>{messages.inPoint}</span>
        <span>{slowed ? messages.sourceSlowed(tenths.format(source)) : messages.sourceLength(clock(source))}</span>
      </p>
      {full ? (
        <div className={styles.inPointBar} data-full>
          <span className={styles.inPointWindow} style={{ "--share": 1 } as CSSProperties} />
        </div>
      ) : (
        <Slider.Root
          className={styles.inPointBar}
          min={0}
          max={latest}
          step={STEP}
          value={[from]}
          disabled={locked}
          onValueChange={([to]) => setDraft(to)}
          onValueCommit={(value) => void commit(value)}
          onPointerDown={pressed}
          onPointerMove={moved}
          onPointerUp={released}
          onPointerCancel={released}
        >
          <Slider.Thumb
            className={styles.inPointWindow}
            style={{ "--share": length / source } as CSSProperties}
            aria-label={messages.inPoint}
            aria-valuetext={timecode(from)}
            aria-disabled={locked || undefined}
            // radix drops a disabled thumb's tabindex: kept focusable, the
            // focus stays on it while the edit a key sent is answered.
            tabIndex={locked ? -1 : 0}
          />
        </Slider.Root>
      )}
    </section>
  );
}
