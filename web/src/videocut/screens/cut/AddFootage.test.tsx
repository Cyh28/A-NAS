import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse } from "msw";
import { beforeEach, describe, expect, it } from "vitest";

import { http, server } from "../../../test/server";
import { VenusFake } from "../../mocks/fake";
import { videocutHandlers } from "../../mocks/handlers";
import { messages } from "../../ui/messages";
import { VideoCutPanel } from "../../VideoCutPanel";
import { byDay } from "./AddFootage";

// 添加素材 · 已导入素材 (M7-4), on the stand-ins: a video of the project put in
// the selected shot, undone, and held back for the sample and an export.
let fake: VenusFake;
let workId: string;

const file = (name: string, takenAt: string) => ({
  name,
  size: 1000,
  modifiedAt: "2026-11-20T08:00:00Z",
  read: true,
  duration: 12,
  takenAt,
});

beforeEach(() => {
  fake = new VenusFake();
  server.use(...videocutHandlers(fake, http));
  workId = fake.made("k", [
    file("a.mp4", "2026-11-03T09:00:00+08:00"),
    file("b.mp4", "2026-11-02T10:00:00+08:00"),
    file("c.mp4", "2026-11-02T08:00:00+08:00"),
  ]).id;
});

// sentEdits collects the edits posted from here on.
function sentEdits() {
  const bodies: { edit: unknown }[] = [];
  server.events.on("request:start", ({ request }) => {
    if (request.method === "POST" && new URL(request.url).pathname.endsWith("/timeline/edits")) {
      void request
        .clone()
        .json()
        .then((body) => bodies.push(body));
    }
  });
  return bodies;
}

async function openShot(slot: number) {
  render(<VideoCutPanel poll={30} />);
  await userEvent.click(await screen.findByRole("button", { name: fake.project(workId).name }));
  const part = fake.timeline(workId).parts.find((p) => p.slots.some((s) => s.slot === slot));
  if (part) {
    const parts = await screen.findByRole("region", { name: "段落" });
    await userEvent.click(await within(parts).findByRole("button", { name: part.label }));
  }
  await userEvent.click(await screen.findByRole("button", { name: `镜头 ${slot}` }));
  return screen.getByRole("region", { name: messages.thisShot });
}

const stillOf = (panel: HTMLElement) => panel.querySelector("img")?.getAttribute("src");

describe("添加素材 · 已导入素材 (M7-4)", () => {
  it("puts an imported video in the shot from its middle, and undoes it", async () => {
    const edits = sentEdits();
    const panel = await openShot(3);
    const before = stillOf(panel);
    const timeline = fake.timeline(workId);
    const part = timeline.parts.find((p) => p.index === timeline.shots[2].part)?.label ?? "";

    await userEvent.click(within(panel).getByRole("button", { name: messages.addFootage }));
    const dialog = await screen.findByRole("dialog", { name: messages.addFootage });
    expect(dialog).toHaveTextContent(messages.placeInto(3, part));
    const imported = within(dialog).getByRole("region", { name: messages.importedFootage });
    expect(imported).toHaveTextContent(messages.importedByDay);
    // By the day they were shot, in the order shot; videos in the film too.
    const first = await within(imported).findByRole("button", { name: /^11-02 周一 第 1 段$/ });
    expect(within(imported).getByRole("button", { name: /^11-02 周一 第 2 段$/ })).toBeInTheDocument();
    expect(within(imported).getByRole("button", { name: /^11-03 周二 第 1 段$/ })).toBeInTheDocument();
    expect(imported).toHaveTextContent("2 段");

    await userEvent.click(first);
    // The dialog closes, and the shot is the video's middle (12 seconds, a 2-second slot).
    await waitFor(() => expect(screen.queryByRole("dialog", { name: messages.addFootage })).toBeNull());
    expect(await screen.findByText(messages.done.replace(3))).toBeInTheDocument();
    const shot = fake.timeline(workId).shots.find((s) => s.slot === 3);
    const c = fake.assetsOf(workId).find((asset) => asset.takenAt === "2026-11-02T08:00:00+08:00");
    expect(edits.at(-1)).toMatchObject({ edit: { kind: "place", slot: 3, assetId: c?.assetId } });
    expect(shot).toMatchObject({ assetId: c?.assetId, from: 5, to: 7, anchor: true });
    await waitFor(() => expect(stillOf(panel)).not.toBe(before));

    const undo = screen.getByRole("button", { name: messages.undo });
    await waitFor(() => expect(undo).toBeEnabled());
    await userEvent.click(undo);
    expect(await screen.findByText(messages.undone)).toBeInTheDocument();
    await waitFor(() => expect(stillOf(panel)).toBe(before));
  });

  it("shows a day's first five and +N, which shows the rest (待产品确认)", async () => {
    workId = fake.made(
      "seven",
      Array.from({ length: 7 }, (_, i) => file(`d${i}.mp4`, `2026-11-04T0${i}:00:00+08:00`)),
    ).id;
    const panel = await openShot(1);
    await userEvent.click(within(panel).getByRole("button", { name: messages.addFootage }));
    const dialog = await screen.findByRole("dialog", { name: messages.addFootage });
    const day = (n: number) => within(dialog).queryByRole("button", { name: `11-04 周三 第 ${n} 段` });
    await waitFor(() => expect(day(5)).toBeInTheDocument());
    expect(day(6)).toBeNull();
    const more = within(dialog).getByRole("button", { name: messages.footageMore("11-04 周三", 2) });
    expect(more).toHaveTextContent("+2");
    await userEvent.click(more);
    expect(day(7)).toBeInTheDocument();
    expect(within(dialog).queryByText("+2")).toBeNull();
    // The dialog stays open: +N puts nothing in.
    expect(screen.getByRole("dialog", { name: messages.addFootage })).toBeInTheDocument();
  });

  it("closes without a change on 关闭", async () => {
    const edits = sentEdits();
    const panel = await openShot(2);
    await userEvent.click(within(panel).getByRole("button", { name: messages.addFootage }));
    const dialog = await screen.findByRole("dialog", { name: messages.addFootage });
    await userEvent.click(within(dialog).getByRole("button", { name: messages.close }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(edits).toHaveLength(0);
    // Esc closed the dialog alone: the shot is still selected.
    await userEvent.click(within(panel).getByRole("button", { name: messages.addFootage }));
    await screen.findByRole("dialog", { name: messages.addFootage });
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByRole("region", { name: messages.thisShot })).toBeInTheDocument();
  });

  it("says when the videos could not be read, and reads them again", async () => {
    let fail = true;
    server.use(
      http.get("/api/v1/videocut/projects/{projectId}/assets", ({ params, response }) =>
        fail ? response.untyped(HttpResponse.error()) : response(200).json({ items: fake.assetsOf(params.projectId) }),
      ),
    );
    const panel = await openShot(2);
    await userEvent.click(within(panel).getByRole("button", { name: messages.addFootage }));
    const dialog = await screen.findByRole("dialog", { name: messages.addFootage });
    expect(await within(dialog).findByText(messages.importedFailed, {}, { timeout: 5_000 })).toBeInTheDocument();
    fail = false;
    await userEvent.click(within(dialog).getByRole("button", { name: messages.retry }));
    expect(await within(dialog).findByRole("button", { name: /^11-02 周一 第 1 段$/ })).toBeInTheDocument();
  });

  it("is greyed for the sample, and says nothing more (PRD A.5)", async () => {
    render(<VideoCutPanel poll={30} />);
    await userEvent.click(await screen.findByRole("button", { name: "示例" }));
    await userEvent.click(await screen.findByRole("button", { name: "镜头 2" }));
    const panel = screen.getByRole("region", { name: messages.thisShot });
    const add = within(panel).getByRole("button", { name: messages.addFootage });
    expect(add).toBeDisabled();
    expect(within(panel).queryByText(messages.sampleReadOnly)).toBeNull();
  });

  it("goes, dialog and all, when the film starts exporting (PRD A.5)", async () => {
    const edits = sentEdits();
    const panel = await openShot(2);
    await userEvent.click(within(panel).getByRole("button", { name: messages.addFootage }));
    await screen.findByRole("dialog", { name: messages.addFootage });
    // Another tab exports: the page reads it, and takes the selection away.
    act(() => {
      fake.options.advanceOnRead = false;
      fake.export(workId, "e");
    });
    expect(await screen.findByRole("progressbar", { name: messages.exportProgress })).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog", { name: messages.addFootage })).toBeNull());
    expect(screen.queryByRole("region", { name: messages.thisShot })).toBeNull();
    expect(edits).toHaveLength(0);
  });

  it("is greyed while an edit is being made (PRD A.5 处理中)", async () => {
    const panel = await openShot(2);
    let finish = () => {};
    const held = new Promise<void>((resolve) => {
      finish = resolve;
    });
    server.use(
      http.post("/api/v1/videocut/projects/{projectId}/timeline/edits", async ({ params, request, response }) => {
        const body = await request.json();
        await held;
        return response(200).json(fake.edit(params.projectId, body.baseRevision, body.edit));
      }),
    );
    const add = within(panel).getByRole("button", { name: messages.addFootage });
    await waitFor(() => expect(within(panel).getAllByRole("button", { name: /^候选 \d$/ })).toHaveLength(6));
    await userEvent.click(within(panel).getAllByRole("button", { name: /^候选 \d$/ })[0]);
    await waitFor(() => expect(add).toBeDisabled());
    finish();
    await waitFor(() => expect(add).toBeEnabled());
  });
});

describe("byDay", () => {
  const video = (assetId: string, takenAt?: string, analysis: "done" | "running" | "skipped" = "done") => ({
    assetId,
    analysis,
    addedAt: "2026-12-01T00:00:00Z",
    ...(takenAt && { takenAt }),
  });

  it("lists the analysed videos by the day shot, in order, 未知日期 last", () => {
    const days = byDay([
      video("late", "2026-11-03T09:00:00+08:00"),
      video("none"),
      video("second", "2026-11-02T10:00:00+08:00"),
      video("first", "2026-11-02T08:00:00+08:00"),
      // 09:30 there, 01:30 UTC: after first, before second, though its text sorts first.
      video("between", "2026-11-02T01:30:00Z"),
      video("running", "2026-11-02T09:00:00+08:00", "running"),
      video("skipped", "2026-11-02T09:00:00+08:00", "skipped"),
    ]);
    expect(days.map(({ day, videos }) => [day, videos.map((v) => v.assetId)])).toEqual([
      ["2026-11-02", ["first", "between", "second"]],
      ["2026-11-03", ["late"]],
      [undefined, ["none"]],
    ]);
  });
});
