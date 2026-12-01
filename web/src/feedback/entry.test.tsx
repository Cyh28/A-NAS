import { act, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { setSession } from "../api/client";
import { feedbackHandlers, feedbackItem } from "../test/handlers/feedback";
import { formOf, http, server } from "../test/server";
import { openFeedback, useFeedbackAvailable } from "./entry";
import { FeedbackChannel } from "./FeedbackChannel";

const capture = vi.hoisted(() => ({ result: undefined as Blob | undefined }));
vi.mock("./capture", async (original) => ({
  ...(await original<typeof import("./capture")>()),
  captureDesktop: vi.fn(async () => {
    if (!capture.result) throw new Error("capture failed");
    return capture.result;
  }),
}));

const heic = feedbackItem("feedback:heic", { text: "希望相册支持 HEIC", createdAt: "2026-10-12T07:00:00Z" });

beforeEach(() => {
  setSession({
    csrfToken: "csrf-test",
    expiresAt: "2026-10-12T20:00:00Z",
    user: {
      id: "user:owner",
      username: "owner",
      role: "admin",
      status: "active",
      createdAt: "2026-10-01T00:00:00Z",
      mustChangePassword: false,
    },
  });
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: vi.fn(() => "blob:preview"), revokeObjectURL: vi.fn() }));
  capture.result = undefined;
});
afterEach(() => {
  vi.unstubAllGlobals();
  setSession();
});

// A 反馈 button in some window, as Venus's 作品卡 has: shown only while there
// is a panel to open.
function ElsewhereButton() {
  const available = useFeedbackAvailable();
  return available ? (
    <button type="button" onClick={() => openFeedback()}>
      作品反馈
    </button>
  ) : null;
}

function Desktop({ elsewhere = true }: { elsewhere?: boolean }) {
  return (
    <>
      {elsewhere && <ElsewhereButton />}
      <FeedbackChannel />
    </>
  );
}

describe("从外部打开问题反馈", () => {
  it("has nothing to open without a desktop on the page", () => {
    const { result } = renderHook(useFeedbackAvailable);
    expect(result.current).toBe(false);
    expect(openFeedback()).toBe(false);
  });

  it("opens the desktop's panel, sends with a captured image, and gives focus back to what opened it", async () => {
    const created = feedbackItem("feedback:new", { text: "作品卡封面没出来", createdAt: "2026-10-12T09:00:00Z" });
    const posts: Request[] = [];
    let items = [heic];
    server.use(
      ...feedbackHandlers(() => items),
      http.post("/api/v1/feedback", ({ request, response }) => {
        posts.push(request);
        items = [created, ...items];
        return response(201).json(created);
      }),
    );
    capture.result = new Blob(["webp"], { type: "image/webp" });
    const user = userEvent.setup();
    render(<Desktop />);

    const elsewhere = screen.getByRole("button", { name: "作品反馈" });
    await user.click(elsewhere);
    const panel = await screen.findByRole("dialog", { name: "问题反馈" });
    // Nothing about where it was opened from is filled in.
    const text = within(panel).getByLabelText<HTMLTextAreaElement>("新反馈内容");
    expect(text.value).toBe("");
    await waitFor(() => expect(document.activeElement).toBe(text));

    await user.type(text, "作品卡封面没出来");
    await user.click(within(panel).getByRole("button", { name: "截取界面" }));
    expect(await within(panel).findByRole("button", { name: "查看界面截图" })).toBeTruthy();
    await user.click(within(panel).getByRole("button", { name: "提交" }));
    expect(await within(panel).findByText("作品卡封面没出来", { ignore: "textarea" })).toBeTruthy();
    expect(posts).toHaveLength(1);
    expect(formOf(posts[0]).get("text")).toBe("作品卡封面没出来");
    expect(formOf(posts[0]).getAll("image")).toHaveLength(1);

    // Asking again while it is open leaves it as it is.
    act(() => expect(openFeedback()).toBe(true));
    expect(screen.getByRole("dialog", { name: "问题反馈" })).toBe(panel);

    await user.click(within(panel).getByRole("button", { name: "关闭问题反馈" }));
    expect(screen.queryByRole("dialog", { name: "问题反馈" })).toBeNull();
    expect(document.activeElement).toBe(elsewhere);
    // The edge button shows again, with the new count, and gets focus back
    // when it is what opened the panel.
    await user.click(screen.getByRole("button", { name: "问题反馈，2 条待处理" }));
    await user.click(within(await screen.findByRole("dialog", { name: "问题反馈" })).getByLabelText("关闭问题反馈"));
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "问题反馈，2 条待处理" }));
  });

  it("focuses the edge button on closing when what opened the panel has gone", async () => {
    server.use(...feedbackHandlers(() => [heic]));
    const user = userEvent.setup();
    const page = render(<Desktop />);

    await user.click(screen.getByRole("button", { name: "作品反馈" }));
    const panel = await screen.findByRole("dialog", { name: "问题反馈" });
    page.rerender(<Desktop elsewhere={false} />);
    await user.click(within(panel).getByRole("button", { name: "关闭问题反馈" }));
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "问题反馈，1 条待处理" }));
  });

  it("stops answering when the desktop leaves the page", () => {
    server.use(...feedbackHandlers(() => [heic]));
    const { result } = renderHook(useFeedbackAvailable);
    const desktop = render(<FeedbackChannel />);
    expect(result.current).toBe(true);
    desktop.unmount();
    expect(result.current).toBe(false);
    expect(openFeedback()).toBe(false);
  });
});
