import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useToasts } from "./feedback";

function Window({ onReady }: { onReady: (toast: ReturnType<typeof useToasts>["toast"]) => void }) {
  const { toast, element } = useToasts();
  onReady(toast);
  return element;
}

describe("a window's toasts", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("keeps a toast whose reasons the member opened until it is closed", () => {
    let toast: ReturnType<typeof useToasts>["toast"] = () => {};
    render(<Window onReady={(value) => (toast = value)} />);
    act(() => {
      toast({ text: "3 个文件没有上传", tone: "error", details: ["a.html：文件是空的", "b.html：文件是空的"] });
      toast({ text: "已上传 2 个页面" });
    });
    fireEvent.click(screen.getByRole("button", { name: "原因" }));
    act(() => vi.advanceTimersByTime(60_000));
    // The other toast went in its time; the one being read is still there.
    expect(screen.queryByText("已上传 2 个页面")).toBeNull();
    expect(screen.getByText("b.html：文件是空的")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "收起" }));
    act(() => vi.advanceTimersByTime(60_000));
    expect(screen.getByText("3 个文件没有上传")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "关闭提示" }));
    expect(screen.queryByText("3 个文件没有上传")).toBeNull();
  });

  it("takes a toast away by itself when its reasons stay folded", () => {
    let toast: ReturnType<typeof useToasts>["toast"] = () => {};
    render(<Window onReady={(value) => (toast = value)} />);
    act(() => toast({ text: "2 张未成功", tone: "error", details: ["a.jpg：已不存在"] }));
    act(() => vi.advanceTimersByTime(9_000));
    expect(screen.queryByText("2 张未成功")).toBeNull();
  });
});
