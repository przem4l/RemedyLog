import { act, createElement, StrictMode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AuthProvider, useAuth } from "../src/auth/AuthProvider";
import { clearSession, getRefreshToken, setRefreshToken } from "../src/auth/session";

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.useFakeTimers();
  clearSession();
  setRefreshToken("valid-refresh");
  container = document.createElement("div");
  document.body.append(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  clearSession();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function CurrentUser() {
  const { user } = useAuth();
  return createElement("p", null, user?.email ?? "Signed out");
}

function TicketsProbe() {
  const { client, user } = useAuth();
  return createElement(
    "button",
    {
      type: "button",
      onClick: () => {
        void client.listTickets().catch(() => undefined);
      },
    },
    user?.email ?? "Signed out",
  );
}

function response(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status });
}

describe("session recovery", () => {
  it("retains the session on throttling and restores it automatically", async () => {
    let refreshCalls = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url === "/api/refresh") {
          refreshCalls++;
          return refreshCalls === 1
            ? response(429, { error: "Too many requests" })
            : response(200, { token: "access", refresh_token: "rotated-refresh" });
        }
        return new Headers(init?.headers).has("Authorization")
          ? response(200, { id: "1", email: "admin@ghost.local", role: "admin" })
          : response(401, { error: "Unauthorized" });
      }),
    );
    await act(async () =>
      root.render(
        createElement(
          StrictMode,
          null,
          createElement(AuthProvider, null, createElement(CurrentUser)),
        ),
      ),
    );
    expect(getRefreshToken()).toBe("valid-refresh");
    expect(container.textContent).toContain("Restoring your session");
    expect(container.textContent).not.toContain("Signed out");
    await act(async () => vi.advanceTimersByTimeAsync(5000));
    expect(container.textContent).toContain("admin@ghost.local");
    expect(getRefreshToken()).toBe("rotated-refresh");
    expect(refreshCalls).toBe(2);
  });

  it.each(["network", "server"])(
    "offers retry after a %s failure without losing the token",
    async (failure) => {
      let failing = true;
      vi.stubGlobal(
        "fetch",
        vi.fn(async () => {
          if (failing) {
            if (failure === "network") throw new TypeError("Failed to fetch");
            return response(503, { error: "Unavailable" });
          }
          return response(200, { id: "1", email: "admin@ghost.local", role: "admin" });
        }),
      );
      await act(async () =>
        root.render(createElement(AuthProvider, null, createElement(CurrentUser))),
      );
      expect(getRefreshToken()).toBe("valid-refresh");
      expect(container.textContent).not.toContain("Signed out");
      failing = false;
      await act(async () => container.querySelector<HTMLButtonElement>("button")!.click());
      expect(container.textContent).toContain("admin@ghost.local");
    },
  );

  it("ends the session on boot when refresh is rejected with 401", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => response(401, { error: "Unauthorized" })),
    );
    await act(async () =>
      root.render(createElement(AuthProvider, null, createElement(CurrentUser))),
    );
    expect(getRefreshToken()).toBeNull();
    expect(container.textContent).toBe("Signed out");
  });

  it("ends the session when refresh is rejected with 401 after boot", async () => {
    let refreshCalls = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url === "/api/refresh") {
          refreshCalls++;
          return refreshCalls === 1
            ? response(200, { token: "access", refresh_token: "rotated-refresh" })
            : response(401, { error: "Unauthorized" });
        }
        if (url === "/api/users" && new Headers(init?.headers).has("Authorization")) {
          return response(200, { id: "1", email: "admin@ghost.local", role: "admin" });
        }
        return response(401, { error: "Unauthorized" });
      }),
    );
    await act(async () =>
      root.render(createElement(AuthProvider, null, createElement(TicketsProbe))),
    );
    expect(container.textContent).toBe("admin@ghost.local");

    await act(async () => container.querySelector<HTMLButtonElement>("button")!.click());

    expect(refreshCalls).toBe(2);
    expect(getRefreshToken()).toBeNull();
    expect(container.textContent).toBe("Signed out");
  });
});
