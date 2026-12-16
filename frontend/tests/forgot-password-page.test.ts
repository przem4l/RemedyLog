import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "../src/api/client";
import { ForgotPasswordPage } from "../src/pages/ForgotPasswordPage";

const forgotPassword = vi.fn<(email: string) => Promise<{ message: string }>>();

vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({ user: null, ready: true, client: { forgotPassword } }),
}));

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  forgotPassword.mockReset();
  container = document.createElement("div");
  document.body.append(container);
  root = createRoot(container);
  act(() => root.render(createElement(MemoryRouter, null, createElement(ForgotPasswordPage))));
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.unstubAllGlobals();
});

async function submitEmail(email: string) {
  const input = container.querySelector<HTMLInputElement>('input[type="email"]')!;
  const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
  await act(async () => {
    setValue.call(input, email);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => {
    container.querySelector("form")!.requestSubmit();
  });
}

function text(selector: string) {
  return container.querySelector(selector)?.textContent ?? null;
}

describe("ForgotPasswordPage", () => {
  it("shows the server message after a request", async () => {
    forgotPassword.mockResolvedValue({ message: "If the account exists, a link was sent." });
    await submitEmail("a@b.c");
    expect(forgotPassword).toHaveBeenCalledWith("a@b.c");
    expect(text('[role="status"]')).toBe("If the account exists, a link was sent.");
    expect(text('[role="alert"]')).toBeNull();
  });

  it("asks the user to wait when throttled instead of showing the raw error", async () => {
    forgotPassword.mockRejectedValue(new ApiError(429, "rate limit exceeded"));
    await submitEmail("a@b.c");
    expect(text('[role="alert"]')).toBe("Wait a moment, then try again.");
  });

  it("shows the API error text for other failures", async () => {
    forgotPassword.mockRejectedValue(new ApiError(400, "invalid email"));
    await submitEmail("a@b.c");
    expect(text('[role="alert"]')).toBe("invalid email");
    expect(text('[role="status"]')).toBeNull();
  });
});
