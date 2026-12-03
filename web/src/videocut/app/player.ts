// The film page's preview (M6-1). Playing the shots' proxies one after the
// other is the player feature's; the skeleton has where the playhead is and
// that it follows the selected shot: clicking a shot card only selects it,
// and the player, not the shot track, moves to its start.
import { useEffect, useEffectEvent } from "react";

import type { Shot } from "../api/client";
import { useCut, useCutStore } from "./cutStore";
import { useTimeline } from "./features";

// startOf is where the shot in slot starts, if the film has one there.
const startOf = (shots: Shot[] | undefined, slot: number | null) => shots?.find((s) => s.slot === slot)?.start;

// usePlayer does not answer the playhead: it moves every frame, and the
// player would redraw with it. What shows it reads useCut((s) => s.playhead),
// and only the tracks' pointer and the time code do.
export function usePlayer(workId: string) {
  const store = useCutStore();
  const shots = useTimeline(workId, false).data?.shots;
  const seekToSlot = (slot: number) => {
    const start = startOf(shots, slot);
    if (start !== undefined) store.set({ playhead: start });
  };
  return { seekToSlot };
}

/** Mounted once by the film page: the playhead goes to a shot when it is selected. */
export function useFollowSelection(workId: string) {
  const store = useCutStore();
  const selected = useCut((state) => state.selectedSlot);
  const shots = useTimeline(workId, false).data?.shots;
  // Only a new selection moves it: an edit changes the shots, and the
  // editor has put the playhead where the film plays again from.
  const follow = useEffectEvent((slot: number | null) => {
    const start = startOf(shots, slot);
    if (start !== undefined) store.set({ playhead: start });
  });
  useEffect(() => follow(selected), [selected]);
}
