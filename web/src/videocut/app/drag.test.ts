import { describe, expect, it } from "vitest";

import { carriesCandidate, dragCandidate, droppedCandidate } from "./drag";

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
