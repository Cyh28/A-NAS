import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { useSnapshot } from "./useSnapshot";

afterEach(() => hide(false));
// hide shows or hides the page as a browser does; TanStack Query hears it on
// the window, so the event bubbles there.
function hide(hidden: boolean) {
  Object.defineProperty(document, "hidden", { configurable: true, value: hidden });
  Object.defineProperty(document, "visibilityState", { configurable: true, value: hidden ? "hidden" : "visible" });
  document.dispatchEvent(new Event("visibilitychange", { bubbles: true }));
}
// advance moves the clock by ms and 5 ms more, so TanStack Query delivers
// what arrived meanwhile: it tells the hook on a zero-delay timer, which the
// fake clock sets 1 ms ahead when it is set during a tick.
const advance = (ms: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
    for (let step = 0; step < 5; step++) await vi.advanceTimersByTimeAsync(1);
  });

it("waits for a slow reading, starts the next two seconds after it and keeps 60 distinct readings", async () => {
  vi.useFakeTimers();
  let finish: (value: { observedAt: string }) => void = () => {};
  const read = vi.fn(
    (_signal: AbortSignal) =>
      new Promise<{ observedAt: string }>((resolve) => {
        finish = resolve;
      }),
  );
  const hook = renderHook(() => useSnapshot(read));
  await advance(6000);
  expect(read).toHaveBeenCalledTimes(1);
  await act(async () => finish({ observedAt: "first" }));
  await advance(0);
  expect(hook.result.current.data?.observedAt).toBe("first");
  // The answer came 5 ms ago; the next reading starts two seconds after it.
  await advance(1980);
  expect(read).toHaveBeenCalledTimes(1);
  await advance(20);
  expect(read).toHaveBeenCalledTimes(2);
  for (let index = 0; index < 65; index++) {
    await act(async () => finish({ observedAt: String(index) }));
    await advance(2000);
  }
  expect(hook.result.current.history).toHaveLength(60);
  expect(hook.result.current.history[0].observedAt).toBe("5");
  // The same reading twice adds nothing.
  await act(async () => finish({ observedAt: "64" }));
  await advance(0);
  expect(hook.result.current.history).toHaveLength(60);
  expect(hook.result.current.history.at(-1)?.observedAt).toBe("64");
  await advance(2000);
  hook.unmount();
  expect(read.mock.lastCall?.[0].aborted).toBe(true);
});

it("keeps the last data through a failed reading and recovers without adding a point", async () => {
  vi.useFakeTimers();
  const read = vi
    .fn()
    .mockResolvedValueOnce({ observedAt: "first" })
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValue({ observedAt: "next" });
  const hook = renderHook(() => useSnapshot(read));
  await advance(0);
  await advance(2000);
  expect(hook.result.current.data?.observedAt).toBe("first");
  expect(hook.result.current.error).toBeTruthy();
  expect(hook.result.current.history).toHaveLength(1);
  await advance(2000);
  expect(hook.result.current.data?.observedAt).toBe("next");
  expect(hook.result.current.error).toBe("");
  expect(hook.result.current.history).toHaveLength(2);
});

it("reads nothing while the page is hidden and reads again as soon as it shows", async () => {
  vi.useFakeTimers();
  let observation = 0;
  const read = vi.fn(async () => ({ observedAt: String(observation++) }));
  renderHook(() => useSnapshot(read));
  await advance(0);
  expect(read).toHaveBeenCalledTimes(1);
  await act(async () => hide(true));
  await advance(10_000);
  expect(read).toHaveBeenCalledTimes(1);
  await act(async () => hide(false));
  await advance(0);
  expect(read).toHaveBeenCalledTimes(2);
});

it("retains only the requested history limit for large task snapshots", async () => {
  vi.useFakeTimers();
  let observation = 0;
  const read = async () => ({ observedAt: String(observation++) });
  const hook = renderHook(() => useSnapshot(read, 1));
  await advance(0);
  await advance(6000);
  expect(hook.result.current.history).toHaveLength(1);
  expect(hook.result.current.history[0].observedAt).toBe("3");
});
