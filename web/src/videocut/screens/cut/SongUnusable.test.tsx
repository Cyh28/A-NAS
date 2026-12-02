import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";

import { http, server } from "../../../test/server";
import { VenusFake } from "../../mocks/fake";
import { videocutHandlers } from "../../mocks/handlers";
import { ToastProvider } from "../../ui/Toast";
import { SongUnusable } from "./SongUnusable";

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

function show(id: string) {
  const client = new QueryClient();
  const work = structuredClone(fake.project(id));
  return render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <SongUnusable work={work} />
      </ToastProvider>
    </QueryClientProvider>,
  );
}

describe("配乐不可用 after generating (#781)", () => {
  it("offers the song choice while the snapshot's song is unusable, and nothing else changes", async () => {
    const id = fake.create("k", [file]).project.id;
    fake.chooseSong(id, { source: "imported", id: "song:mine", title: "我的歌.mp3", duration: 120 });
    fake.generate(id, "g");
    fake.songUnusable(id);
    show(id);
    expect(await screen.findByRole("status")).toHaveTextContent("配乐不可用，请换一首");
    const music = screen.getByRole("region", { name: "配乐" });
    await userEvent.click(await within(music).findByRole("radio", { name: "回家" }));
    await waitFor(() => expect(fake.project(id).settings.song?.id).toBe("builtin:home"));
    // Still uploading: only the snapshot's song changed.
    expect(fake.project(id).state).toBe("uploading");
  });

  it("shows nothing while the song is usable", async () => {
    const id = fake.create("k", [file]).project.id;
    fake.generate(id, "g");
    show(id);
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("region", { name: "配乐" })).toBeNull();
  });
});
