import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import App from "../App";
import { serveDesktop, session } from "../test/handlers/shell";
import { apiError, http, server } from "../test/server";
import { BootSplash, bootIdentSeenKey, shouldPlayBootIdent } from "./BootSplash";
import type { BootIdentHooks } from "./bootIdent";

const ident = vi.hoisted(() => ({
  hooks: undefined as BootIdentHooks | undefined,
  supported: true,
  skip: vi.fn(),
  stop: vi.fn(),
}));

vi.mock("./bootIdent", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./bootIdent")>()),
  startBootIdent: (_canvas: HTMLCanvasElement, hooks: BootIdentHooks) => {
    ident.hooks = hooks;
    return ident.supported ? { skip: ident.skip, stop: ident.stop } : null;
  },
}));

beforeEach(() => {
  localStorage.clear();
  ident.hooks = undefined;
  ident.supported = true;
  ident.skip.mockClear();
  ident.stop.mockClear();
});

afterEach(() => vi.unstubAllGlobals());

const owner = "user:owner",
  alice = "user:alice";

// The splash is all a BootSplash renders, when it plays.
const splashIn = (container: HTMLElement) => container.firstElementChild as HTMLElement | null;

describe("boot splash", () => {
  it("plays once per account and hands over to the desktop when the ident ends", () => {
    const { container, unmount } = render(<BootSplash userId={owner} />);
    expect(splashIn(container)?.querySelector("canvas")).not.toBeNull();
    expect(localStorage.getItem(bootIdentSeenKey(owner))).toBe("1");

    act(() => ident.hooks!.onFade(0.4));
    expect(splashIn(container)!.style.opacity).toBe("0.4");

    act(() => ident.hooks!.onDone());
    expect(splashIn(container)).toBeNull();
    expect(ident.stop).toHaveBeenCalled();
    unmount();

    expect(shouldPlayBootIdent(owner)).toBe(false);
    expect(splashIn(render(<BootSplash userId={owner} />).container)).toBeNull();
  });

  it("still plays for another account in the same browser", () => {
    localStorage.setItem(bootIdentSeenKey(owner), "1");
    expect(shouldPlayBootIdent(alice)).toBe(true);
    expect(splashIn(render(<BootSplash userId={alice} />).container)).not.toBeNull();
    expect(localStorage.getItem(bootIdentSeenKey(alice))).toBe("1");
  });

  it("skips on a pointer or any key without letting keys reach the page", () => {
    const { container } = render(<BootSplash userId={owner} />);
    const pageKeys = vi.fn();
    document.body.addEventListener("keydown", pageKeys);

    fireEvent.pointerDown(splashIn(container)!);
    const key = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
    document.body.dispatchEvent(key);

    expect(ident.skip).toHaveBeenCalledTimes(2);
    expect(key.defaultPrevented).toBe(true);
    expect(pageKeys).not.toHaveBeenCalled();
    document.body.removeEventListener("keydown", pageKeys);
  });

  it("goes straight to the desktop when the ident cannot start, and does not count it as seen", () => {
    ident.supported = false;
    expect(splashIn(render(<BootSplash userId={owner} />).container)).toBeNull();
    expect(localStorage.getItem(bootIdentSeenKey(owner))).toBeNull();
  });

  it("never plays for users who prefer reduced motion", () => {
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("reduce") }));
    expect(shouldPlayBootIdent(owner)).toBe(false);
    expect(splashIn(render(<BootSplash userId={owner} />).container)).toBeNull();
    expect(localStorage.getItem(bootIdentSeenKey(owner))).toBeNull();
  });

  it("opens the desktop after signing in, never the sign-in page", async () => {
    serveDesktop();
    server.use(
      http.get("/api/v1/session", ({ response }) =>
        response.untyped(
          HttpResponse.json(apiError("authentication_required", "authentication is required"), { status: 401 }),
        ),
      ),
      http.post("/api/v1/session", ({ response }) => response(200).json(session)),
    );
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("heading", { name: "欢迎回来" });
    expect(ident.hooks).toBeUndefined();

    await user.type(screen.getByLabelText("账号"), "owner");
    await user.type(screen.getByLabelText("密码"), "correct horse battery staple");
    await user.click(screen.getByRole("button", { name: "登录" }));
    await screen.findByRole("region", { name: "桌面应用" });
    expect(ident.hooks).toBeDefined();
    expect(localStorage.getItem(bootIdentSeenKey(session.user.id))).toBe("1");
  });
});
