import { useEffect } from "react";

import { WINDOW_ID } from "../desktop/windowSnapshot";

/**
 * Set on an app window while the companion's box covers part of it. Some graphics drivers (Chromium with Direct3D 11
 * on Intel) paint a light band down a blurred window, the full height of the window, in the columns where the
 * companion's transparent video covers it; a window with this mark drops its blur (desktop.module.css).
 */
export const UNDER_COMPANION = "data-under-companion";

/** The companion's box: dsh-pet's root, as large as its video. */
const COMPANION_BOX = ".dsh-pet-root";

/** Marks the windows the box overlaps and clears the mark on the others; with no box, on all of them. */
export function markWindowsUnder(box: DOMRectReadOnly | null, windows: Iterable<Element>): void {
  for (const element of windows) {
    const r = element.getBoundingClientRect();
    const covered =
      box !== null &&
      r.width > 0 &&
      r.height > 0 &&
      box.left < r.right &&
      box.right > r.left &&
      box.top < r.bottom &&
      box.bottom > r.top;
    if (covered && !element.hasAttribute(UNDER_COMPANION)) element.setAttribute(UNDER_COMPANION, "");
    if (!covered && element.hasAttribute(UNDER_COMPANION)) element.removeAttribute(UNDER_COMPANION);
  }
}

/**
 * Keeps the windows the companion covers marked while it is shown: rechecked whenever the page changes a style, a
 * class or what is shown (she walks, a window moves, opens or closes), once per batch of changes, or is resized.
 */
export function useGlassUnderCompanion(shown: boolean): void {
  useEffect(() => {
    const windows = () => document.querySelectorAll(`[${WINDOW_ID}]`);
    if (!shown) {
      markWindowsUnder(null, windows());
      return;
    }
    const check = () =>
      markWindowsUnder(document.querySelector(COMPANION_BOX)?.getBoundingClientRect() ?? null, windows());
    // The observer hands over each batch of changes at once, so a walk is checked once a frame.
    const observer = new MutationObserver(check);
    observer.observe(document.body, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: ["style", "class", "hidden"],
    });
    window.addEventListener("resize", check);
    check();
    return () => {
      observer.disconnect();
      window.removeEventListener("resize", check);
      markWindowsUnder(null, windows());
    };
  }, [shown]);
}
