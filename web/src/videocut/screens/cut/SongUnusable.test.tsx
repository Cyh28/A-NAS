import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { http, server } from "../../../test/server";
import type { Project } from "../../api/client";
import { VenusFake } from "../../mocks/fake";
import { videocutHandlers } from "../../mocks/handlers";
import { ToastProvider } from "../../ui/Toast";
import { SongUnusable } from "./SongUnusable";

// The picker opens with chooseFiles; here it hands over chosen.
const picked = vi.hoisted(() => ({ files: [] as File[] }));
vi.mock("../../../lib/pickedFiles", async (actual) => ({
  ...(await actual<typeof import("../../../lib/pickedFiles")>()),
  chooseFiles: (_options: unknown, onChosen: (files: File[]) => void) => onChosen(picked.files),
}));

let fake: VenusFake;
const file = {
  name: "a.mov",
  size: 1,
  modifiedAt: "2026-11-20T08:00:00Z",
  read: true,
  takenAt: "2026-11-02T20:00:00+08:00",
};

beforeEach(() => {
  fake = new VenusFake({ advanceOnRead: false, uploadsArrive: false });
  server.use(...videocutHandlers(fake, http));
});

function tree(client: QueryClient, work: Project) {
  return (
    <QueryClientProvider client={client}>
      <ToastProvider>
        <SongUnusable work={work} />
      </ToastProvider>
    </QueryClientProvider>
  );
}

function show(id: string) {
  const client = new QueryClient();
  const view = render(tree(client, structuredClone(fake.project(id))));
  // The page shows the project as it is next, or another one.
  const next = (other = id) => view.rerender(tree(client, structuredClone(fake.project(other))));
  return { next };
}

// importSong imports name through the song choice, as the member does.
async function importSong(id: string, name: string) {
  picked.files = [new File(["x"], name)];
  // The choice shows once the catalog is in.
  const music = screen.getByRole("region", { name: "配乐" });
  await userEvent.click(await within(music).findByRole("button", { name: "导入音乐" }));
  await waitFor(() => expect(fake.project(id).settings.song?.title).toBe(name));
}

// unusable is a project uploading whose imported song was found unusable.
function unusable() {
  const id = fake.create("k", [file]).project.id;
  fake.chooseSong(id, { source: "imported", id: "song:mine", title: "我的歌.mp3", duration: 120 });
  fake.generate(id, "g");
  fake.songUnusable(id);
  return id;
}

describe("配乐不可用 after generating (#781)", () => {
  it("offers the song choice while the snapshot's song is unusable, and nothing else changes", async () => {
    const id = unusable();
    show(id);
    expect(await screen.findByRole("status")).toHaveTextContent("配乐不可用，请换一首");
    const music = screen.getByRole("region", { name: "配乐" });
    await userEvent.click(await within(music).findByRole("radio", { name: "回家" }));
    await waitFor(() => expect(fake.project(id).settings.song?.id).toBe("builtin:home"));
    // Still uploading: only the snapshot's song changed.
    expect(fake.project(id).state).toBe("uploading");
  });

  it("stays while the song imported instead is analysed: back when it is unusable too, gone once one is ready", async () => {
    const id = unusable();
    const { next } = show(id);
    expect(await screen.findByRole("status")).toHaveTextContent("配乐不可用，请换一首");
    await importSong(id, "又一首.mp3");
    next();
    expect(screen.getByRole("status")).toHaveTextContent("新配乐正在分析节拍");
    expect(within(screen.getByRole("region", { name: "配乐" })).getByText("分析节拍中")).toBeInTheDocument();
    // No beats in this one either.
    fake.songUnusable(id);
    next();
    expect(screen.getByRole("status")).toHaveTextContent("配乐不可用，请换一首");
    await importSong(id, "第三首.mp3");
    next();
    expect(screen.getByRole("status")).toHaveTextContent("新配乐正在分析节拍");
    fake.songReady(id);
    next();
    expect(screen.queryByRole("status")).toBeNull();
    expect(fake.project(id).state).toBe("uploading");
  });

  it("stays while failed for its song too", async () => {
    const id = unusable();
    fake.fail(id, "generate", "song_unusable");
    const { next } = show(id);
    expect(await screen.findByRole("status")).toHaveTextContent("配乐不可用，请换一首");
    await importSong(id, "又一首.mp3");
    next();
    expect(screen.getByRole("status")).toHaveTextContent("新配乐正在分析节拍");
  });

  it("says nothing of another project's song being analysed", async () => {
    const id = unusable();
    const { next } = show(id);
    expect(await screen.findByRole("status")).toHaveTextContent("配乐不可用，请换一首");
    // Another project, its own song still being analysed since before generating.
    const other = fake.create("k2", [file]).project.id;
    fake.chooseSong(other, { source: "imported", id: "song:other", title: "别的.mp3", duration: 120 });
    fake.generate(other, "g2");
    next(other);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("shows nothing while the song is usable", async () => {
    const id = fake.create("k", [file]).project.id;
    fake.generate(id, "g");
    show(id);
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("region", { name: "配乐" })).toBeNull();
  });
});
