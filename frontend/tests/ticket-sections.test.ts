import { describe, expect, it } from "vitest";

import { ApiError } from "../src/api/client";
import { loadSection, sectionError, ticketLoadFailure } from "../src/tickets/sections";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe("sectionError", () => {
  it("prefers the API message", () => {
    expect(sectionError(new ApiError(500, "audit unavailable"), "Couldn't load audit.")).toBe(
      "audit unavailable",
    );
  });

  it("falls back for non-API errors", () => {
    expect(sectionError(new TypeError("Failed to fetch"), "Couldn't load audit.")).toBe(
      "Couldn't load audit.",
    );
    expect(sectionError("boom", "Couldn't load comments.")).toBe("Couldn't load comments.");
  });
});

describe("loadSection", () => {
  it("returns the value on success", async () => {
    await expect(loadSection(async () => [1, 2], "x")).resolves.toEqual({
      ok: true,
      value: [1, 2],
    });
  });

  it("never rejects: async and sync failures become a section error", async () => {
    await expect(
      loadSection(() => Promise.reject(new ApiError(403, "forbidden")), "Couldn't load comments."),
    ).resolves.toEqual({ ok: false, error: "forbidden" });
    await expect(
      loadSection(() => {
        throw new Error("sync");
      }, "Couldn't load attachments."),
    ).resolves.toEqual({ ok: false, error: "Couldn't load attachments." });
  });

  it("starts sections in parallel and one failure does not block the others", async () => {
    const comments = deferred<string[]>();
    const attachments = deferred<string[]>();
    const audit = deferred<string[]>();
    const started: string[] = [];
    const all = Promise.all([
      loadSection(() => {
        started.push("comments");
        return comments.promise;
      }, "Couldn't load comments."),
      loadSection(() => {
        started.push("attachments");
        return attachments.promise;
      }, "Couldn't load attachments."),
      loadSection(() => {
        started.push("audit");
        return audit.promise;
      }, "Couldn't load audit."),
    ]);

    // All three requests are in flight before any of them settles.
    expect(started).toEqual(["comments", "attachments", "audit"]);

    audit.resolve(["log"]);
    attachments.reject(new TypeError("Failed to fetch"));
    comments.resolve(["hi"]);

    await expect(all).resolves.toEqual([
      { ok: true, value: ["hi"] },
      { ok: false, error: "Couldn't load attachments." },
      { ok: true, value: ["log"] },
    ]);
  });
});

describe("ticketLoadFailure", () => {
  it.each([403, 404])("redirects to the queue with the API message on %i", (status) => {
    expect(ticketLoadFailure(new ApiError(status, "ticket not found"))).toEqual({
      redirect: true,
      flash: "ticket not found",
    });
  });

  it("keeps other failures on the page", () => {
    expect(ticketLoadFailure(new ApiError(500, "boom"))).toEqual({
      redirect: false,
      error: "boom",
    });
    expect(ticketLoadFailure(new TypeError("Failed to fetch"))).toEqual({
      redirect: false,
      error: "Something went wrong.",
    });
  });
});
