import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { http, server } from "../../../test/server";
import { localImport } from "../../app/localImport";
import { SAMPLE_ID, VenusFake } from "../../mocks/fake";
import { videocutHandlers } from "../../mocks/handlers";
import { VideoCutPanel } from "../../VideoCutPanel";

// The browser's reading stands in here: jsdom decodes no video. A held
// file waits until let go.
const reading = vi.hoisted(() => ({ held: new Set<string>(), waiting: [] as (() => void)[] }));
vi.mock("../../lib/localRead", async (actual) => ({
  ...(await actual<typeof import("../../lib/localRead")>()),
  readMetadata: async (file: File) => {
    if (reading.held.has(file.name)) await new Promise<void>((go) => reading.waiting.push(go));
    return { duration: 8, width: 1920, height: 1080, takenAt: "2026-11-02T20:00:00+08:00" };
  },
  readFirstFrame: async () => new Blob(["jpeg"], { type: "image/jpeg" }),
}));

const modified = Date.parse("2026-11-20T08:00:00Z");
const video = (name: string) => new File([new Uint8Array(10)], name, { lastModified: modified });

// drop drops files on the import panel, as from the system's file manager.
function drop(files: File[]) {
  const target = within(screen.getByRole("region", { name: "导入" })).getByRole("button", { name: /选择视频|下一步/ })
    .parentElement as HTMLElement;
  fireEvent.drop(target.closest("[class*=dropTarget]") ?? target, {
    dataTransfer: { types: ["Files"], items: [], files },
  });
}

let fake: VenusFake;
beforeEach(() => {
  fake = new VenusFake({ advanceOnRead: false });
  server.use(...videocutHandlers(fake, http));
});

afterEach(() => {
  localImport.clear();
  reading.held.clear();
});

describe("the start page", () => {
  it("reads the files dropped, makes a project of them on 下一步 and keeps the list (M2-1, M2-2)", async () => {
    render(<VideoCutPanel poll={30} />);
    await screen.findByText("把这趟旅行的视频拖到这里");
    drop([video("a.mov"), video("b.mov"), video("c.mkv")]);
    expect(await screen.findByText("跳过1个不支持的文件")).toBeInTheDocument();
    const panel = screen.getByRole("region", { name: "导入" });
    await waitFor(() => expect(within(panel).getAllByText("已导入")).toHaveLength(2));
    expect(within(panel).getByText("2段")).toBeInTheDocument();
    expect(within(panel).getByText("0:16·11-02·1天")).toBeInTheDocument();
    expect(within(panel).getByText("2段已就绪")).toBeInTheDocument();
    await userEvent.click(within(panel).getByRole("button", { name: "下一步" }));
    // The prepare page, of a project made of the list.
    expect(await screen.findByRole("region", { name: "M3-3" })).toBeInTheDocument();
    const [made] = fake.list().items;
    expect(made).toMatchObject({ state: "pending", fileCount: 2, filesRead: 2 });
    await userEvent.click(screen.getByRole("button", { name: "返回" }));
    const back = await screen.findByRole("region", { name: "导入" });
    expect(within(back).getByText("2段")).toBeInTheDocument();
    expect(within(back).getAllByText("已导入")).toHaveLength(2);
  });

  it("opens the prepare page once one file is read, the rest read there (读了一部分就能进准备页)", async () => {
    reading.held.add("b.mov");
    render(<VideoCutPanel poll={30} />);
    await screen.findByText("把这趟旅行的视频拖到这里");
    drop([video("a.mov"), video("b.mov")]);
    const panel = screen.getByRole("region", { name: "导入" });
    const next = await within(panel).findByRole("button", { name: "下一步" });
    await waitFor(() => expect(next).toBeEnabled());
    expect(within(panel).getByText("导入1/2")).toBeInTheDocument();
    await userEvent.click(next);
    await screen.findByRole("region", { name: "M3-3" });
    expect(fake.list().items[0]).toMatchObject({ state: "importing", filesRead: 1, fileCount: 2 });
    for (const go of reading.waiting.splice(0)) go();
    await waitFor(() => expect(fake.list().items[0]).toMatchObject({ state: "pending", filesRead: 2 }));
  });

  it("says what it left of a drop: past 4 GiB, other formats and past 200 (不支持的格式和超限)", async () => {
    render(<VideoCutPanel poll={30} />);
    await screen.findByText("把这趟旅行的视频拖到这里");
    const huge = video("huge.mp4");
    Object.defineProperty(huge, "size", { value: 5 * 1024 ** 3 });
    const many = Array.from({ length: 204 }, (_, i) => video(`${i}.mp4`));
    drop([...many.slice(0, 100), huge, video("x.mkv"), video("y.mkv"), ...many.slice(100)]);
    expect(await screen.findByText("跳过1个超过4GiB的文件")).toBeInTheDocument();
    expect(screen.getByText("跳过2个不支持的文件")).toBeInTheDocument();
    expect(screen.getByText("已取前200段")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "导入" })).getByText("200段")).toBeInTheDocument();
  });

  it("shows the projects newest first with their state, the sample last, and deletes one after asking (M1-1, M1-2)", async () => {
    const older = fake.create("k1", [
      { name: "a.mp4", size: 1, modifiedAt: "2026-11-20T08:00:00Z", read: true },
    ]).project;
    const newer = fake.create("k2", [
      { name: "b.mp4", size: 1, modifiedAt: "2026-11-20T08:00:00Z", read: false },
    ]).project;
    fake.generate(older.id, "g");
    render(<VideoCutPanel poll={30} />);
    const works = await screen.findByRole("region", { name: "作品" });
    await waitFor(() =>
      expect(
        within(works)
          .getAllByRole("button", { name: /./ })
          .filter((b) => b.getAttribute("aria-describedby")),
      ).toHaveLength(3),
    );
    const cards = within(works)
      .getAllByRole("button")
      .filter((button) => button.getAttribute("aria-describedby"));
    // The generated one changed last; the sample is last.
    expect(cards.map((card) => card.getAttribute("aria-describedby"))).toEqual([
      `state-${older.id}`,
      `state-${newer.id}`,
      `state-${SAMPLE_ID}`,
    ]);
    expect(cards[0]).toHaveAccessibleDescription("上传中 0/1");
    expect(cards[1]).toHaveAccessibleDescription("导入中 0/1");
    expect(cards[2]).toHaveAccessibleDescription("已完成 · 0:30");
    // The sample cannot be deleted.
    expect(within(cards[2].closest("article") as HTMLElement).queryByRole("button", { name: "删除" })).toBeNull();

    await userEvent.click(within(cards[0].closest("article") as HTMLElement).getByRole("button", { name: "删除" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent(`删除「${older.name}」？`);
    expect(dialog).toHaveTextContent("成片和编排会删除，不可恢复。正在处理的任务会停止。");
    await userEvent.click(within(dialog).getByRole("button", { name: "删除" }));
    expect(await screen.findByText("已删除")).toBeInTheDocument();
    await waitFor(() => expect(document.getElementById(`state-${older.id}`)).toBeNull());
    expect(fake.list().items.map((item) => item.id)).toEqual([newer.id, SAMPLE_ID]);
  });
});
