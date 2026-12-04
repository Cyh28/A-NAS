import { describe, expect, it } from "vitest";

import { dayOf, daysName } from "./days";

describe("days of a trip", () => {
  it("names them as the server does", () => {
    expect(daysName(["2026-11-07T10:00:00+08:00", "2026-11-02T09:00:00+08:00", "2026-11-04T20:00:00+08:00"])).toBe(
      "11-02至11-07·3天",
    );
    expect(daysName(["2026-11-02T09:00:00+08:00", "2026-11-02T23:30:00+08:00"])).toBe("11-02·1天");
    expect(daysName(["2025-12-30T09:00:00+08:00", "2026-01-02T09:00:00+08:00"])).toBe("2025-12-30至2026-01-02·2天");
    expect(daysName([undefined])).toBe("未知日期");
  });

  it("takes the day where the file was shot", () => {
    // 23:30 in Auckland is the 2nd there, the 1st in Beijing.
    expect(dayOf("2026-11-02T00:30:00+13:00")).toBe("2026-11-02");
    expect(dayOf(undefined)).toBeUndefined();
  });
});
