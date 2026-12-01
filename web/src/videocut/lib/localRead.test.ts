import { describe, expect, it } from "vitest";

import { inLocalOffset, metadataOf, refusal, takenAt } from "./localRead";

// The tests hold in any time zone the machine is in: a time without an
// offset is compared with inLocalOffset.
const modified = new Date("2026-10-07T02:00:00Z");

describe("reading a video in the browser", () => {
  it("takes MP4, MOV and M4V up to 4 GiB", () => {
    expect(refusal({ name: "IMG_0001.MOV", size: 1 })).toBeUndefined();
    expect(refusal({ name: "a.m4v", size: 4 * 1024 ** 3 })).toBeUndefined();
    expect(refusal({ name: "a.mkv", size: 1 })).toBe("format");
    expect(refusal({ name: "a.mp4", size: 4 * 1024 ** 3 + 1 })).toBe("too_large");
  });

  it("keeps the offset a phone wrote where it was shot", () => {
    // As mediainfo.js reads an iPhone's com.apple.quicktime.creationdate.
    expect(takenAt({ Recorded_Date: "2026-09-27 13:19:05+13:00" }, modified)).toBe("2026-09-27T13:19:05+13:00");
    expect(takenAt({ Recorded_Date: "2026-09-27T13:19:05+1300" }, modified)).toBe("2026-09-27T13:19:05+13:00");
  });

  it("puts a time in UTC in the browser's offset, and uses the change time without one", () => {
    const local = inLocalOffset(new Date("2026-09-29T07:06:23Z"));
    expect(takenAt({ Encoded_Date: "2026-09-29 07:06:23 UTC" }, modified)).toBe(local);
    expect(takenAt({ Recorded_Date: "2026-09-29 07:06:23 UTC" }, modified)).toBe(local);
    // A camera's empty date is no date.
    expect(takenAt({ Encoded_Date: "1904-01-01 00:00:00 UTC" }, modified)).toBe(inLocalOffset(modified));
    expect(takenAt(undefined, modified)).toBe(inLocalOffset(modified));
  });

  it("writes a time in the browser's offset as the server reads it", () => {
    const at = new Date("2026-09-29T07:06:23Z");
    const written = inLocalOffset(at);
    expect(written).toMatch(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d[+-]\d\d:\d\d$/);
    expect(new Date(written).getTime()).toBe(at.getTime());
  });

  it("gives the size as shown, after a quarter turn", () => {
    const tracks = (rotation: string) => ({
      general: { Duration: "6.252", Recorded_Date: "2026-09-27 13:19:05+13:00" },
      video: { Width: 1920, Height: 1080, Rotation: rotation },
    });
    expect(metadataOf(tracks("90.000"), modified)).toEqual({
      duration: 6.252,
      width: 1080,
      height: 1920,
      takenAt: "2026-09-27T13:19:05+13:00",
    });
    expect(metadataOf(tracks("180.000"), modified)).toMatchObject({ width: 1920, height: 1080 });
    expect(metadataOf({ general: { Duration: 3 } }, modified)).toBeUndefined();
  });
});
