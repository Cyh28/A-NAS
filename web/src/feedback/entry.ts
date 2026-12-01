// 问题反馈 opened from elsewhere on the page, such as a 反馈 button in an app's
// window (Venus's 作品卡 and 成片页): the same panel as the desktop's edge
// button, with nothing filled in for the member. The desktop's FeedbackChannel
// answers; with none on the page there is nothing to open, and callers hide
// their button.
import { useEffect, useEffectEvent, useSyncExternalStore } from "react";

// opener shows the panel; from is what to focus again when it closes.
type Opener = (from: HTMLElement | undefined) => void;

let opener: Opener | undefined;
const listeners = new Set<() => void>();

function changed() {
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

const available = () => opener !== undefined;

/**
 * Opens 问题反馈 and says whether it could: false when no desktop is on the
 * page. The element that had focus gets it back when the panel closes.
 */
export function openFeedback(): boolean {
  if (!opener) return false;
  const focused = document.activeElement;
  opener(focused instanceof HTMLElement && focused !== document.body ? focused : undefined);
  return true;
}

/** Whether openFeedback has a panel to open, for showing a 反馈 button. */
export const useFeedbackAvailable = () => useSyncExternalStore(subscribe, available, available);

/** FeedbackChannel answers openFeedback while it is mounted. */
export function useFeedbackOpener(open: Opener) {
  const answer = useEffectEvent(open);
  useEffect(() => {
    const mine: Opener = (from) => answer(from);
    opener = mine;
    changed();
    return () => {
      // A later channel may have taken over; it keeps answering.
      if (opener !== mine) return;
      opener = undefined;
      changed();
    };
  }, []);
}
