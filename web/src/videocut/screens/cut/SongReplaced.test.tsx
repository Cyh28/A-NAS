import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { VenusFake } from "../../mocks/fake";
import { SongReplaced } from "./SongReplaced";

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
});

// generating is a project that chose 回家, imported a song and asked to
// generate while it was analysed.
function generating() {
  const id = fake.create("k", [file]).project.id;
  fake.settings(id, { builtinSong: "builtin:home" });
  fake.chooseSong(id, { source: "imported", id: "song:mine", title: "我的歌.mp3", duration: 120 });
  fake.generate(id, "g");
  return id;
}

const show = (id: string) => render(<SongReplaced work={structuredClone(fake.project(id))} />);

describe("导入的歌识别不到节拍 after generating (PRD v0.5 3.4)", () => {
  it("says which song the server used instead, in one line", () => {
    const id = generating();
    fake.songUnusable(id);
    show(id);
    expect(screen.getByRole("status")).toHaveTextContent("导入的歌识别不到节拍，已改用「回家」");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("says nothing while the imported song is analysed, or once it is ready", () => {
    const id = generating();
    const view = show(id);
    expect(screen.queryByRole("status")).toBeNull();
    fake.songReady(id);
    view.rerender(<SongReplaced work={structuredClone(fake.project(id))} />);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("says nothing once the film is made", () => {
    const id = generating();
    fake.songUnusable(id);
    const work = structuredClone(fake.project(id));
    work.state = "ready";
    render(<SongReplaced work={work} />);
    expect(screen.queryByRole("status")).toBeNull();
  });
});
