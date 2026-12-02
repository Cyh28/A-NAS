import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { previewOf } from "./previews";
import { useUploads } from "./uploads";

// Each upload waits until the test finishes it.
const sending = new Map<string, { resolve: (value: unknown) => void; reject: (error: Error) => void }>();
vi.mock("./api", () => ({
  uploadPhoto: (_libraryId: string, file: File) =>
    new Promise((resolve, reject) => sending.set(file.name, { resolve, reject })),
  addToAlbum: () => Promise.resolve(),
}));
vi.mock("./previews", () => ({ previewOf: vi.fn(() => Promise.resolve({})) }));

const target = { libraryId: "library:mine", albumId: "album:trip", label: "相册“旅行”" };
const photos = (...names: string[]) => names.map((name) => new File(["x"], name, { type: "image/jpeg" }));
// finish completes the upload named, or the first one under way.
const finish = async (name = [...sending.keys()][0]) => {
  await act(async () => {
    sending.get(name)?.resolve({ id: `photo:${name}`, liveVideoMissing: false });
    sending.delete(name);
    // Added to the album, then marked done.
    await new Promise((settle) => setTimeout(settle, 0));
  });
};

// fail stops the upload named with a network error.
const fail = async (name: string) => {
  await act(async () => {
    sending.get(name)?.reject(new Error("断网了"));
    sending.delete(name);
  });
};

afterEach(() => {
  sending.clear();
  vi.mocked(previewOf).mockClear();
});

describe("the upload queue's count", () => {
  it("keeps counting files a view dropped once finished, and starts again after the queue was idle", async () => {
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add(photos("a.jpg", "b.jpg", "c.jpg"), target));
    expect(result.current.run).toEqual({ total: 3, done: 0, video: false });

    await finish();
    // An album view drops finished previews at once (usePlaceUploads).
    act(() => result.current.prune());
    expect(result.current.items).toHaveLength(2);
    expect(result.current.run).toEqual({ total: 3, done: 1, video: false });

    // More chosen while these upload join the same count.
    act(() => result.current.add(photos("d.jpg"), target));
    expect(result.current.run).toEqual({ total: 4, done: 1, video: false });

    for (let left = 3; left > 0; left--) await finish();
    expect(result.current.run).toEqual({ total: 4, done: 4, video: false });

    act(() => result.current.add(photos("e.jpg"), target));
    expect(result.current.run).toEqual({ total: 1, done: 0, video: false });
  });

  it("leaves refused files out and counts a retried one once", async () => {
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add([...photos("a.jpg"), new File(["x"], "notes.txt", { type: "text/plain" })], target));
    expect(result.current.run).toEqual({ total: 1, done: 0, video: false });

    await fail("a.jpg");
    const failed = result.current.items.find((item) => item.name === "a.jpg");
    expect(failed?.state).toBe("failed");
    act(() => result.current.retry(failed?.key ?? ""));
    expect(result.current.run).toEqual({ total: 1, done: 0, video: false });
    await finish("a.jpg");
    expect(result.current.run).toEqual({ total: 1, done: 1, video: false });
  });

  it("adds a file retried after the run ended to the run it starts", async () => {
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add(photos("a.jpg", "b.jpg"), target));
    await fail("a.jpg");
    await fail("b.jpg");
    const key = (name: string) => result.current.items.find((item) => item.name === name)?.key ?? "";

    act(() => result.current.retry(key("a.jpg")));
    expect(result.current.run).toEqual({ total: 1, done: 0, video: false });
    // b is retried while a is still on its way.
    act(() => result.current.retry(key("b.jpg")));
    expect(result.current.run).toEqual({ total: 2, done: 0, video: false });
    // a done while b is still on its way: 1 of 2, not 1 of 1 at 100%.
    await finish("a.jpg");
    expect(result.current.run).toEqual({ total: 2, done: 1, video: false });
    await finish("b.jpg");
    expect(result.current.run).toEqual({ total: 2, done: 2, video: false });
  });

  it("adds a file left over from an earlier run to the run under way", async () => {
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add(photos("a.jpg"), target));
    await fail("a.jpg");
    act(() => result.current.add(photos("c.jpg", "d.jpg"), target));
    expect(result.current.run).toEqual({ total: 2, done: 0, video: false });

    act(() => result.current.retry(result.current.items.find((item) => item.name === "a.jpg")?.key ?? ""));
    expect(result.current.run).toEqual({ total: 3, done: 0, video: false });
  });
});

describe("the upload queue's unit", () => {
  it("remembers a video in the run after a view drops it once done", async () => {
    vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:clip");
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add([new File(["x"], "clip.mp4", { type: "video/mp4" }), ...photos("a.jpg")], target));
    expect(result.current.run).toEqual({ total: 2, done: 0, video: true });
    await finish("clip.mp4");
    act(() => result.current.prune());
    expect(result.current.items.some((item) => item.video)).toBe(false);
    expect(result.current.run).toEqual({ total: 2, done: 1, video: true });
    vi.restoreAllMocks();
  });
});

describe("refused photos", () => {
  it("still get a small copy, unless too big to decode", () => {
    const huge = new File(["x"], "panorama.jpg", { type: "image/jpeg" });
    Object.defineProperty(huge, "size", { value: 300 * 1024 ** 2 });
    const odd = new File(["x"], "scan.tiff", { type: "image/tiff" });
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add([huge, odd], target));
    expect(result.current.items.every((item) => item.rejected)).toBe(true);
    expect(vi.mocked(previewOf).mock.calls.map(([file]) => file.name)).toEqual(["scan.tiff"]);
  });
});
