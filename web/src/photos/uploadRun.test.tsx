import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useUploads } from "./uploads";

// Each upload waits until the test finishes it.
const sending = new Map<string, { resolve: (value: unknown) => void; reject: (error: Error) => void }>();
vi.mock("./api", () => ({
  uploadPhoto: (_libraryId: string, file: File) =>
    new Promise((resolve, reject) => sending.set(file.name, { resolve, reject })),
  addToAlbum: () => Promise.resolve(),
}));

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

afterEach(() => sending.clear());

describe("the upload queue's count", () => {
  it("keeps counting files a view dropped once finished, and starts again after the queue was idle", async () => {
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add(photos("a.jpg", "b.jpg", "c.jpg"), target));
    expect(result.current.run).toEqual({ total: 3, done: 0 });

    await finish();
    // An album view drops finished previews at once (usePlaceUploads).
    act(() => result.current.prune());
    expect(result.current.items).toHaveLength(2);
    expect(result.current.run).toEqual({ total: 3, done: 1 });

    // More chosen while these upload join the same count.
    act(() => result.current.add(photos("d.jpg"), target));
    expect(result.current.run).toEqual({ total: 4, done: 1 });

    for (let left = 3; left > 0; left--) await finish();
    expect(result.current.run).toEqual({ total: 4, done: 4 });

    act(() => result.current.add(photos("e.jpg"), target));
    expect(result.current.run).toEqual({ total: 1, done: 0 });
  });

  it("leaves refused files out and counts a retried one once", async () => {
    const { result } = renderHook(() => useUploads(() => undefined));
    act(() => result.current.add([...photos("a.jpg"), new File(["x"], "notes.txt", { type: "text/plain" })], target));
    expect(result.current.run).toEqual({ total: 1, done: 0 });

    await act(async () => sending.get("a.jpg")?.reject(new Error("断网了")));
    const failed = result.current.items.find((item) => item.name === "a.jpg");
    expect(failed?.state).toBe("failed");
    act(() => result.current.retry(failed?.key ?? ""));
    expect(result.current.run).toEqual({ total: 1, done: 0 });
    await finish("a.jpg");
    expect(result.current.run).toEqual({ total: 1, done: 1 });
  });
});
