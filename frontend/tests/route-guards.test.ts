import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "../src/App";

let role = "client";

vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({ user: { id: "1", email: "u@ghost.local", role }, ready: true }),
}));
vi.mock("../src/pages/HomePage", () => ({ HomePage: () => "page:home" }));
vi.mock("../src/pages/HandoversPage", () => ({ HandoversPage: () => "page:handovers" }));
vi.mock("../src/pages/SettingsPage", () => ({ SettingsPage: () => "page:settings" }));
vi.mock("../src/pages/SettingsUsersPage", () => ({
  SettingsUsersPage: () => "page:settings-users",
}));

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  container = document.createElement("div");
  document.body.append(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.unstubAllGlobals();
});

function renderAt(path: string, asRole: string) {
  role = asRole;
  act(() =>
    root.render(createElement(MemoryRouter, { initialEntries: [path] }, createElement(App))),
  );
  return container.querySelector(".shell-main")?.textContent;
}

describe("route guards", () => {
  it.each([
    ["/handovers", "client", "page:home"],
    ["/handovers", "junior", "page:handovers"],
    ["/settings", "mid", "page:home"],
    ["/settings", "senior", "page:settings"],
    ["/settings/users", "senior", "page:home"],
    ["/settings/users", "admin", "page:settings-users"],
  ])("%s as %s renders %s", (path, asRole, expected) => {
    expect(renderAt(path, asRole)).toBe(expected);
  });
});
