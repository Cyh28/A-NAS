// The window on top of the desktop, read by what acts only while its own
// window is on top: 剪辑中心's shortcuts (videocut/app/shortcuts.ts), so a
// key meant for another window never edits the film. The desktop publishes
// it when it changes. main dropped the fuller feed with the companion's
// stepping aside (3e5c5fb8); this keeps only which window it is.

/** The window on top, as the desktop knows it. */
export interface FocusedWindow {
  id: string;
}

let focused: FocusedWindow | null = null;

/** Notes the window on top, or that none shows. */
export function publishFocusedWindow(frame: FocusedWindow | null): void {
  focused = frame && { id: frame.id };
}

/** The window on top as the desktop last published it, or null. */
export function focusedWindow(): Readonly<FocusedWindow> | null {
  return focused;
}
