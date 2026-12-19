import { afterEach, describe, expect, it, vi } from "vitest";

import { createApiClient } from "../src/api/client";
import {
  clearSession,
  getAccessToken,
  getRefreshToken,
  setAccessToken,
  setRefreshToken,
} from "../src/auth/session";
import { queuePollMs } from "../src/tickets/metrics";

// docs/usage.md "Auth": the access token lives only in memory, the refresh token
// in sessionStorage (a reload keeps it, closing the tab drops it). Nothing
// else is written to Web Storage, and nothing to cookies.
const store = {
  getAccess: getAccessToken,
  setAccess: setAccessToken,
  getRefresh: getRefreshToken,
  setRefresh: setRefreshToken,
  clear: clearSession,
};

// A Map-backed Storage, so the test does not depend on how the runtime
// provides Web Storage.
function memoryStorage(): Storage {
  const data = new Map<string, string>();
  return {
    get length() {
      return data.size;
    },
    clear: () => data.clear(),
    getItem: (key) => data.get(key) ?? null,
    key: (i) => Array.from(data.keys())[i] ?? null,
    removeItem: (key) => void data.delete(key),
    setItem: (key, value) => void data.set(key, String(value)),
  };
}

function storedValues(storage: Storage): string[] {
  return Array.from(
    { length: storage.length },
    (_, i) => storage.getItem(storage.key(i) ?? "") ?? "",
  );
}

afterEach(() => {
  clearSession();
  vi.unstubAllGlobals();
});

describe("claims: where the SPA keeps tokens", () => {
  it("keeps the access token in memory and the refresh token in sessionStorage only", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            JSON.stringify({
              token: "access-abc",
              refresh_token: "refresh-xyz",
              user: { id: "u1", email: "a@b.c", role: "client" },
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
      ),
    );
    const session = memoryStorage();
    const local = memoryStorage();
    vi.stubGlobal("sessionStorage", session);
    vi.stubGlobal("localStorage", local);

    await createApiClient(store).login("a@b.c", "pw");

    expect(getAccessToken()).toBe("access-abc");
    expect(storedValues(session)).toEqual(["refresh-xyz"]);
    expect(storedValues(local)).toEqual([]);
    expect(document.cookie).toBe("");

    clearSession();
    expect(getAccessToken()).toBeNull();
    expect(storedValues(session)).toEqual([]);
  });
});

describe("claims: queue polling", () => {
  it("sets the queue poll interval to the 20 seconds in docs/usage.md", () => {
    expect(queuePollMs).toBe(20_000);
  });
});
