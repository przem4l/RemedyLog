import { act, createElement, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ConfirmDialog } from "../src/components/ConfirmDialog";
import { Select } from "../src/components/Select";
import { focusFirstField } from "../src/components/focus";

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

function key(target: Element, value: string, shiftKey = false) {
  act(() => {
    target.dispatchEvent(new KeyboardEvent("keydown", { key: value, shiftKey, bubbles: true }));
  });
}

describe("Select keyboard navigation", () => {
  function Category() {
    const [value, setValue] = useState("Hardware");
    return createElement(Select, {
      value,
      onChange: setValue,
      options: ["Hardware", "Software", "Other"].map((value) => ({ value, label: value })),
    });
  }

  it("moves between options and returns focus after selecting", () => {
    act(() => root.render(createElement(Category)));
    const trigger = container.querySelector<HTMLButtonElement>(".field-select-trigger")!;
    trigger.focus();
    act(() => trigger.click());
    expect(document.activeElement?.textContent).toBe("Hardware");
    key(document.activeElement!, "ArrowDown");
    expect(document.activeElement?.textContent).toBe("Software");
    act(() => (document.activeElement as HTMLButtonElement).click());
    expect(trigger.textContent).toBe("Software");
    expect(container.querySelector('[role="listbox"]')).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });

  it("supports arrows, Home, End and Escape without committing a value", () => {
    act(() => root.render(createElement(Category)));
    const trigger = container.querySelector<HTMLButtonElement>(".field-select-trigger")!;
    trigger.focus();
    key(trigger, "ArrowDown");
    expect(container.querySelector('[role="listbox"]')).not.toBeNull();
    key(document.activeElement!, "End");
    expect(document.activeElement?.textContent).toBe("Other");
    key(document.activeElement!, "Home");
    expect(document.activeElement?.textContent).toBe("Hardware");
    key(document.activeElement!, "ArrowUp");
    expect(document.activeElement?.textContent).toBe("Other");
    key(document.activeElement!, "Escape");
    expect(container.querySelector('[role="listbox"]')).toBeNull();
    expect(trigger.textContent).toBe("Hardware");
    expect(document.activeElement).toBe(trigger);
  });
});

describe("confirmation keyboard access", () => {
  function Confirmation({ busy = false }: { busy?: boolean }) {
    const [open, setOpen] = useState(false);
    return createElement(
      "div",
      null,
      createElement("button", { onClick: () => setOpen(true) }, "Delete"),
      open
        ? createElement(ConfirmDialog, {
            title: "Move to trash?",
            busy,
            onConfirm: () => setOpen(false),
            onCancel: () => setOpen(false),
          })
        : null,
    );
  }

  it("focuses Cancel, contains Tab and restores focus on Escape", () => {
    act(() => root.render(createElement(Confirmation)));
    const trigger = container.querySelector("button")!;
    trigger.focus();
    act(() => trigger.click());
    const dialog = container.querySelector('[role="dialog"]')!;
    const [confirm, cancel] = dialog.querySelectorAll("button");
    expect(document.activeElement).toBe(cancel);
    key(cancel, "Tab");
    expect(document.activeElement).toBe(confirm);
    key(confirm, "Tab", true);
    expect(document.activeElement).toBe(cancel);
    key(cancel, "Escape");
    expect(container.querySelector('[role="dialog"]')).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });

  it("keeps a busy confirmation open on Escape and backdrop clicks", () => {
    act(() => root.render(createElement(Confirmation, { busy: true })));
    act(() => container.querySelector("button")!.click());
    const dialog = container.querySelector<HTMLElement>('[role="dialog"]')!;
    expect(document.activeElement).toBe(dialog);
    key(dialog, "Escape");
    act(() => dialog.click());
    expect(container.querySelector('[role="dialog"]')).toBe(dialog);
  });
});

describe("Select accessible name", () => {
  it("names the trigger by its label and current value", () => {
    act(() =>
      root.render(
        createElement(Select, {
          label: "Role for a@b.local",
          value: "mid",
          onChange: () => {},
          options: [
            { value: "junior", label: "Junior" },
            { value: "mid", label: "Mid" },
          ],
        }),
      ),
    );
    const trigger = container.querySelector<HTMLButtonElement>(".field-select-trigger")!;
    const ids = (trigger.getAttribute("aria-labelledby") ?? "").split(" ");
    expect(ids).toHaveLength(2);
    const name = ids.map((id) => document.getElementById(id)?.textContent).join(" ");
    expect(name).toBe("Role for a@b.local Mid");
  });
});

describe("focusFirstField", () => {
  it("focuses the first enabled control, else the fallback", () => {
    const form = document.createElement("form");
    form.innerHTML =
      '<button type="button" disabled>off</button><input id="first" /><button type="submit">Go</button>';
    container.append(form);
    focusFirstField(form);
    expect(document.activeElement?.id).toBe("first");

    const empty = document.createElement("div");
    const fallback = document.createElement("button");
    container.append(empty, fallback);
    focusFirstField(empty, fallback);
    expect(document.activeElement).toBe(fallback);
  });
});
