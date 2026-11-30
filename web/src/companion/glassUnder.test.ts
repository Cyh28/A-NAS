import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { markWindowsUnder, UNDER_COMPANION, useGlassUnderCompanion } from "./glassUnder";

/** An element laid out at the given box: jsdom lays nothing out. */
function placed(element: HTMLElement, left: number, top: number, width: number, height: number): HTMLElement {
  element.getBoundingClientRect = () => new DOMRect(left, top, width, height);
  return element;
}

function appWindow(id: string, left: number, top: number, width: number, height: number): HTMLElement {
  const element = document.createElement("section");
  element.setAttribute("data-window-id", id);
  document.body.append(placed(element, left, top, width, height));
  return element;
}

/** Lets the page hand its changes to the observer. */
const changes = async () => {
  await Promise.resolve();
};

afterEach(() => {
  document.body.replaceChildren();
});

describe("the windows the companion covers", () => {
  it("marks only the windows its box overlaps, and clears the mark once it no longer does", () => {
    const settings = appWindow("settings", 240, 56, 1020, 700);
    const files = appWindow("files", 700, 300, 520, 330);
    const minimized = appWindow("music", 0, 0, 0, 0);
    // The companion's 240×135 box beside the settings window, 63 pixels of it over the window's left edge.
    markWindowsUnder(new DOMRect(63, 340, 240, 135), [settings, files, minimized]);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(true);
    expect(files.hasAttribute(UNDER_COMPANION)).toBe(false);
    expect(minimized.hasAttribute(UNDER_COMPANION)).toBe(false);
    // Just touching is not covering.
    markWindowsUnder(new DOMRect(0, 340, 240, 135), [settings]);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(false);
  });

  it("follows the companion while it is shown, and leaves no mark behind once it is not", async () => {
    const settings = appWindow("settings", 240, 56, 1020, 700);
    // The box is the stage that holds the video; the root above it is left out (see the next test).
    const root = placed(document.createElement("div"), 0, 0, 0, 0);
    root.className = "dsh-pet-root";
    const stage = placed(document.createElement("div"), 63, 340, 240, 135);
    stage.className = "dsh-pet-stage";
    root.append(stage);
    document.body.append(root);
    const { rerender, unmount } = renderHook(({ shown }) => useGlassUnderCompanion(shown), {
      initialProps: { shown: true },
    });
    await act(changes);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(true);
    // She walks off the window: her root's style changes.
    placed(stage, 0, 340, 240, 135);
    root.style.left = "0px";
    await act(changes);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(false);
    placed(stage, 63, 340, 240, 135);
    root.style.left = "63px";
    await act(changes);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(true);
    // Hidden on this device, then shown again.
    rerender({ shown: false });
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(false);
    rerender({ shown: true });
    await act(changes);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(true);
    unmount();
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(false);
  });

  it("measures the video's stage, which hangs below her root by the padding under her feet", async () => {
    // Her feet 6 px above the title bar; the stage, moved down 11 px, covers its top 5 px.
    const settings = appWindow("settings", 240, 300, 1020, 400);
    const root = placed(document.createElement("div"), 200, 159, 240, 135);
    root.className = "dsh-pet-root";
    root.append(placed(document.createElement("div"), 200, 170, 240, 135));
    root.firstElementChild?.setAttribute("class", "dsh-pet-stage");
    document.body.append(root);
    renderHook(() => useGlassUnderCompanion(true));
    await act(changes);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(true);
  });

  it("looks again once a window's opening animation ends at its full size", async () => {
    const root = document.createElement("div");
    root.className = "dsh-pet-root";
    const stage = placed(document.createElement("div"), 120, 340, 240, 135);
    stage.className = "dsh-pet-stage";
    root.append(stage);
    document.body.append(root);
    // Opening, the window starts a little smaller: 10 px short of her box.
    const settings = appWindow("settings", 370, 56, 1000, 700);
    renderHook(() => useGlassUnderCompanion(true));
    await act(changes);
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(false);
    // At its size it reaches under her; the animation's end changes nothing on the page.
    placed(settings, 340, 56, 1020, 700);
    act(() => {
      settings.dispatchEvent(new Event("animationend", { bubbles: true }));
    });
    expect(settings.hasAttribute(UNDER_COMPANION)).toBe(true);
  });
});
