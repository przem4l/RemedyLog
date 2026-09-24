import { describe, expect, it, vi } from "vitest";

import {
  attachRejectMessage,
  createTicketFlash,
  isAllowedImage,
  takeAllowedImages,
  uploadAfterCreate,
} from "../src/tickets/attachments";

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

describe("takeAllowedImages", () => {
  it("keeps images on the happy path", () => {
    const jpeg = new File(["x"], "jam.jpg", { type: "image/jpeg" });
    const png = new File(["x"], "screen.png", { type: "image/png" });
    expect(takeAllowedImages([jpeg, png])).toEqual({ allowed: [jpeg, png], rejected: false });
  });

  it("rejects a non-image and keeps the rest", () => {
    const jpeg = new File(["x"], "jam.jpg", { type: "image/jpeg" });
    const pdf = new File(["x"], "notes.pdf", { type: "application/pdf" });
    expect(takeAllowedImages([jpeg, pdf])).toEqual({ allowed: [jpeg], rejected: true });
  });
});

describe("createTicketFlash", () => {
  it("keeps queue and assign copy when uploads succeed", () => {
    expect(createTicketFlash(false, 0)).toBe("In queue.");
    expect(createTicketFlash(true, 0)).toBe("Assigned automatically.");
  });

  it("warns when create succeeded but attach failed", () => {
    expect(createTicketFlash(false, 1)).toBe("In queue. Couldn't attach a file.");
    expect(createTicketFlash(true, 2)).toBe("Assigned automatically. Couldn't attach 2 files.");
  });
});

describe("uploadAfterCreate", () => {
  it("uploads allowed files in order", async () => {
    const jpeg = new File(["x"], "jam.jpg", { type: "image/jpeg" });
    const png = new File(["x"], "screen.png", { type: "image/png" });
    const upload = vi.fn().mockResolvedValue({ id: "a1" });
    await expect(uploadAfterCreate([jpeg, png], upload)).resolves.toBe(0);
    expect(upload).toHaveBeenCalledTimes(2);
    expect(upload).toHaveBeenNthCalledWith(1, jpeg);
    expect(upload).toHaveBeenNthCalledWith(2, png);
  });

  it("counts failures and still tries remaining files", async () => {
    const jpeg = new File(["x"], "jam.jpg", { type: "image/jpeg" });
    const png = new File(["x"], "screen.png", { type: "image/png" });
    const upload = vi
      .fn()
      .mockRejectedValueOnce(new Error("too large"))
      .mockResolvedValueOnce({ id: "a2" });
    await expect(uploadAfterCreate([jpeg, png], upload)).resolves.toBe(1);
    expect(upload).toHaveBeenCalledTimes(2);
  });
});

describe("attach copy", () => {
  it("tells the user which types are allowed", () => {
    expect(attachRejectMessage).toMatch(/JPEG/i);
  });
});
