import { renderHook } from "@testing-library/react";
import type { DragEvent } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { carriesCandidate, dragCandidate, droppedCandidate, HOVER_TO_TURN, useTurnWhileDragging } from "./drag";

// transfer stands in for a drag's DataTransfer, which jsdom does not have.
function transfer() {
  const data = new Map<string, string>();
  return {
    effectAllowed: "uninitialized" as DataTransfer["effectAllowed"],
    get types() {
      return [...data.keys()];
    },
    setData: (type: string, value: string) => void data.set(type, value),
    getData: (type: string) => data.get(type) ?? "",
  };
}

describe("dragging a candidate onto a shot card (M8-2)", () => {
  it("carries the beat and where the search hit, as the shot track reads them", () => {
    const data = transfer();
    dragCandidate(data, { beat: "a/3", at: 4.5 });
    expect(data.effectAllowed).toBe("copy");
    expect(carriesCandidate(data)).toBe(true);
    expect(droppedCandidate(data)).toEqual({ beat: "a/3", at: 4.5 });

    const plain = transfer();
    dragCandidate(plain, { beat: "b/1" });
    expect(droppedCandidate(plain)).toEqual({ beat: "b/1" });
  });

  it("reads nothing from another drag, or from data that is not a candidate", () => {
    const file = transfer();
    file.setData("text/plain", "a.mp4");
    expect(carriesCandidate(file)).toBe(false);
    expect(droppedCandidate(file)).toBeUndefined();

    for (const text of ["{", "null", '"a/3"', '{"beat":3}', '{"beat":"a/3","at":"4"}']) {
      const data = transfer();
      data.setData("application/x-venus-candidate", text);
      expect(droppedCandidate(data)).toBeUndefined();
    }
  });
});

describe("turning to a part while a candidate is held over its block (M8-2)", () => {
  afterEach(() => vi.useRealTimers());

  // block renders the hook and gives one block's handlers, with its turns counted.
  function block() {
    vi.useFakeTimers();
    const turned = vi.fn();
    const { result, unmount } = renderHook(() => useTurnWhileDragging());
    const handlers = result.current(turned);
    const event = (data: ReturnType<typeof transfer>) => ({ dataTransfer: data }) as unknown as DragEvent;
    return { handlers, turned, unmount, event };
  }

  it("turns once the candidate has stayed half a second", () => {
    const { handlers, turned, event } = block();
    const data = transfer();
    dragCandidate(data, { beat: "a/3" });
    handlers.onDragEnter(event(data));
    vi.advanceTimersByTime(HOVER_TO_TURN - 1);
    expect(turned).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(turned).toHaveBeenCalledTimes(1);
  });

  it("does not turn for a drag that leaves, drops, carries no candidate, or outlives the blocks", () => {
    const data = transfer();
    dragCandidate(data, { beat: "a/3" });
    for (const end of ["leave", "drop", "unmount"] as const) {
      const { handlers, turned, unmount, event } = block();
      handlers.onDragEnter(event(data));
      if (end === "leave") handlers.onDragLeave();
      if (end === "drop") handlers.onDrop();
      if (end === "unmount") unmount();
      vi.advanceTimersByTime(HOVER_TO_TURN);
      expect(turned).not.toHaveBeenCalled();
    }
    const { handlers, turned, event } = block();
    handlers.onDragEnter(event(transfer()));
    vi.advanceTimersByTime(HOVER_TO_TURN);
    expect(turned).not.toHaveBeenCalled();
  });
});
