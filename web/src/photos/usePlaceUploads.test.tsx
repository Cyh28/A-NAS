import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { Caller } from "./model";
import { readingGivesUpAfter, usePlaceUploads } from "./usePlaceUploads";

vi.mock("./api", () => ({ uploadPhoto: () => new Promise(() => {}), addToAlbum: () => Promise.resolve() }));

const setup = () =>
  renderHook(() =>
    usePlaceUploads({
      caller: {} as Caller,
      toast: () => {},
      setRefreshKey: () => {},
      setAlbumsKey: () => {},
    }),
  );
const picker = () => document.querySelector<HTMLInputElement>("input[type=file]");
// back stands in for the page showing again once the picker is put away.
const back = () => act(() => window.dispatchEvent(new Event("focus")));

beforeEach(() => {
  vi.useFakeTimers();
  document.documentElement.setAttribute("data-touch", "");
});
afterEach(() => {
  vi.useRealTimers();
  document.documentElement.removeAttribute("data-touch");
  picker()?.remove();
});

describe("reading the files a phone's picker hands over", () => {
  it("starts once the page is back, not while the picker is up, and ends when the files come", () => {
    const { result } = setup();
    act(() => result.current.pickFiles());
    // An iPad's picker is a popover: the tray must not say it reads behind it.
    expect(result.current.reading).toBe(false);

    back();
    expect(result.current.reading).toBe(true);

    const input = picker();
    Object.defineProperty(input, "files", { value: [new File(["x"], "a.jpg", { type: "image/jpeg" })] });
    act(() => input?.dispatchEvent(new Event("change")));
    expect(result.current.reading).toBe(false);
  });

  it("ends when the pick is cancelled", () => {
    const { result } = setup();
    act(() => result.current.pickFiles());
    back();
    act(() => picker()?.dispatchEvent(new Event("cancel")));
    expect(result.current.reading).toBe(false);
  });

  it("gives up in a browser that never says a pick was cancelled", () => {
    const { result } = setup();
    act(() => result.current.pickFiles());
    back();
    act(() => vi.advanceTimersByTime(readingGivesUpAfter - 1));
    expect(result.current.reading).toBe(true);
    act(() => vi.advanceTimersByTime(1));
    expect(result.current.reading).toBe(false);
    // Coming back again does not start it over.
    back();
    expect(result.current.reading).toBe(false);
  });

  it("does not wait on a computer, which hands files over at once", () => {
    document.documentElement.removeAttribute("data-touch");
    const { result } = setup();
    act(() => result.current.pickFiles());
    back();
    expect(result.current.reading).toBe(false);
  });
});
