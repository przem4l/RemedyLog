import { act, createElement, StrictMode, useEffect, useSyncExternalStore } from "react";
import { createRoot, type Root } from "react-dom/client";
import { MemoryRouter, Route, Routes, useLocation, type Location } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ResetPasswordPage } from "../src/pages/ResetPasswordPage";

type FakeAuth = {
  user: { id: string; email: string; role: string } | null;
  ready: boolean;
};

let auth: FakeAuth = { user: null, ready: true };
const listeners = new Set<() => void>();
const resetPassword = vi.fn(async () => {});
const client = { passwordPolicy: () => new Promise(() => {}) };

function setAuth(next: FakeAuth) {
  auth = next;
  listeners.forEach((listener) => listener());
}

vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => {
    const state = useSyncExternalStore(
      (listener) => {
        listeners.add(listener);
        return () => listeners.delete(listener);
      },
      () => auth,
    );
    return { ...state, resetPassword, client };
  },
}));

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  auth = { user: null, ready: true };
  resetPassword.mockClear();
  container = document.createElement("div");
  document.body.append(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.unstubAllGlobals();
});

let location: Location;

function LocationProbe({ onLocation }: { onLocation: (next: Location) => void }) {
  const current = useLocation();
  useEffect(() => onLocation(current), [current, onLocation]);
  return null;
}

function recordLocation(next: Location) {
  location = next;
}

async function renderAt(url: string) {
  await act(async () =>
    root.render(
      createElement(
        StrictMode,
        null,
        createElement(
          MemoryRouter,
          { initialEntries: [url] },
          createElement(LocationProbe, { onLocation: recordLocation }),
          createElement(
            Routes,
            null,
            createElement(Route, { path: "/", element: createElement("p", null, "Home") }),
            createElement(Route, {
              path: "/reset-password",
              element: createElement(ResetPasswordPage),
            }),
          ),
        ),
      ),
    ),
  );
}

async function submitPassword(password: string) {
  const input = container.querySelector<HTMLInputElement>('input[type="password"]')!;
  const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
  await act(async () => {
    setValue.call(input, password);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => {
    container.querySelector("form")!.requestSubmit();
  });
}

describe("ResetPasswordPage", () => {
  it("removes the token from the URL for a signed-out visitor and still submits it", async () => {
    await renderAt("/reset-password?from=mail&token=abc123");

    expect(location.pathname).toBe("/reset-password");
    expect(location.search).toBe("?from=mail");
    expect(container.textContent).toContain("Set new password");

    await submitPassword("Correct-horse-1");
    expect(resetPassword).toHaveBeenCalledWith("abc123", "Correct-horse-1");
  });

  it("sends a signed-in user home instead of a blank page", async () => {
    auth = { user: { id: "1", email: "admin@ghost.local", role: "admin" }, ready: true };
    await renderAt("/reset-password?token=abc123");

    expect(location.pathname).toBe("/");
    expect(location.search).toBe("");
    expect(container.textContent).toBe("Home");
  });

  it("strips the token once the session check finishes signed out", async () => {
    auth = { user: null, ready: false };
    await renderAt("/reset-password?token=abc123");
    expect(container.textContent).toBe("");

    await act(async () => setAuth({ user: null, ready: true }));

    expect(location.pathname).toBe("/reset-password");
    expect(location.search).toBe("");
    expect(container.textContent).toContain("Set new password");

    await submitPassword("Correct-horse-1");
    expect(resetPassword).toHaveBeenCalledWith("abc123", "Correct-horse-1");
  });
});
