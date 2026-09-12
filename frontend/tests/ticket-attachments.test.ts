import { describe, expect, it } from "vitest";

import { isAllowedImage } from "../src/tickets/attachments";

describe("attachment types", () => {
  it("allows jpeg png and webp by mime or extension", () => {
    expect(isAllowedImage(new File(["x"], "a.jpg", { type: "image/jpeg" }))).toBe(true);
    expect(isAllowedImage(new File(["x"], "a.png", { type: "image/png" }))).toBe(true);
    expect(isAllowedImage(new File(["x"], "a.webp", { type: "image/webp" }))).toBe(true);
    expect(isAllowedImage(new File(["x"], "scan.webp", { type: "" }))).toBe(true);
    expect(isAllowedImage(new File(["x"], "notes.pdf", { type: "application/pdf" }))).toBe(false);
    expect(isAllowedImage(new File(["x"], "notes.txt", { type: "" }))).toBe(false);
  });
});
