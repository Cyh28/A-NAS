import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it, vi } from "vitest";

import { metadataOf, readMetadata, refusal, takenAt } from "./localRead";
import { inLocalOffset } from "./time";

// In the browser the build gives the WebAssembly an address; under Node the
// library reads it from disk.
vi.mock("mediainfo.js/MediaInfoModule.wasm?url", () => ({
  default: fileURLToPath(import.meta.resolve("mediainfo.js/MediaInfoModule.wasm")),
}));

// The tests hold in any time zone the machine is in: a time without an
// offset is compared with inLocalOffset.
const modified = new Date("2026-10-07T02:00:00Z");

describe("reading a video in the browser", () => {
  it("takes MP4, MOV and M4V up to 4 GiB", () => {
    expect(refusal({ name: "IMG_0001.MOV", size: 1 })).toBeUndefined();
    expect(refusal({ name: "a.m4v", size: 4 * 1024 ** 3 })).toBeUndefined();
    expect(refusal({ name: "a.mkv", size: 1 })).toBe("format");
    // An empty file is no video: the server would refuse the whole list.
    expect(refusal({ name: "IMG_0002.MOV", size: 0 })).toBe("format");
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

// Two-second grey clips ffmpeg made, 1–2 KB each (testdata/README.md):
// what the library itself says of them, read as the browser reads a File.
describe("reading a video with mediainfo.js", () => {
  const clip = (name: string) =>
    new File([readFileSync(`src/videocut/lib/testdata/${name}`)], name, {
      lastModified: modified.getTime(),
    });

  it("reads a phone's clip: its offset, and its size after a quarter turn", async () => {
    expect(await readMetadata(clip("quarter-turn.mov"))).toEqual({
      duration: 2,
      width: 16,
      height: 32,
      takenAt: "2026-09-27T13:19:05+13:00",
    });
  });

  it("reads a camera's clip that has only UTC", async () => {
    expect(await readMetadata(clip("utc-only.mp4"))).toEqual({
      duration: 2,
      width: 32,
      height: 16,
      takenAt: inLocalOffset(new Date("2026-09-29T07:06:23Z")),
    });
  });

  it("rejects a file that is no video", async () => {
    await expect(readMetadata(new File([new Uint8Array(64)], "zeros.mp4"))).rejects.toThrow("not a video");
  });
});
