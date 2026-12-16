import { describe, expect, it, vi } from "vitest";

import {
  ApiError,
  apiUrl,
  createApiClient,
  PasswordChangeRequiredError,
  type TokenStore,
} from "../src/api/client";

function memoryStore(): TokenStore {
  let access: string | null = null;
  let refresh: string | null = null;
  return {
    getAccess: () => access,
    setAccess: (token) => {
      access = token;
    },
    getRefresh: () => refresh,
    setRefresh: (token) => {
      refresh = token;
    },
    clear: () => {
      access = null;
      refresh = null;
    },
  };
}

function authHeader(init?: RequestInit): string | null {
  const headers = init?.headers;
  if (!headers) {
    return null;
  }
  if (headers instanceof Headers) {
    return headers.get("Authorization");
  }
  if (Array.isArray(headers)) {
    const found = headers.find(([key]) => key.toLowerCase() === "authorization");
    return found?.[1] ?? null;
  }
  return headers.Authorization ?? headers.authorization ?? null;
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("createApiClient", () => {
  it("prefixes API paths with an optional base URL", () => {
    expect(apiUrl("/api/login")).toBe("/api/login");
    expect(apiUrl("/api/login", "http://localhost:8080/")).toBe("http://localhost:8080/api/login");
  });

  it("stores tokens on login", async () => {
    const store = memoryStore();
    const client = createApiClient(store, async () =>
      jsonResponse(200, {
        token: "access-1",
        refresh_token: "refresh-1",
        user: { id: "1", email: "a@b.c", role: "junior", created_at: "", updated_at: "" },
      }),
    );

    const session = await client.login("a@b.c", "Secret1!");
    expect(session.user.email).toBe("a@b.c");
    expect(store.getAccess()).toBe("access-1");
    expect(store.getRefresh()).toBe("refresh-1");
  });

  it("loads the public password policy without a session", async () => {
    const store = memoryStore();
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/password-policy");
      expect(init?.method ?? "GET").toBe("GET");
      expect(authHeader(init)).toBeNull();
      return jsonResponse(200, {
        min_length: 8,
        rules: [{ id: "min_length", label: "At least 8 characters", min_length: 8 }],
      });
    });

    const first = await client.passwordPolicy();
    const second = await client.passwordPolicy();
    expect(first.min_length).toBe(8);
    expect(second).toBe(first);
    expect(store.getAccess()).toBeNull();
  });

  it("requests a password reset without storing tokens", async () => {
    const store = memoryStore();
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/users/forgot-password");
      expect(init?.method).toBe("POST");
      expect(authHeader(init)).toBeNull();
      expect(JSON.parse(String(init?.body))).toEqual({ email: "a@b.c" });
      return jsonResponse(200, {
        message: "If that email is registered, you can reset the password.",
      });
    });

    await expect(client.forgotPassword("a@b.c")).resolves.toEqual({
      message: "If that email is registered, you can reset the password.",
    });
    expect(store.getAccess()).toBeNull();
  });

  it("stores tokens after resetting a password", async () => {
    const store = memoryStore();
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/users/reset-password");
      expect(init?.method).toBe("POST");
      expect(JSON.parse(String(init?.body))).toEqual({
        token: "reset-1",
        new_password: "Newpass1!",
      });
      return jsonResponse(200, {
        token: "access-1",
        refresh_token: "refresh-1",
        user: { id: "1", email: "a@b.c", role: "junior", created_at: "", updated_at: "" },
      });
    });

    const session = await client.resetPassword("reset-1", "Newpass1!");
    expect(session.user.email).toBe("a@b.c");
    expect(store.getAccess()).toBe("access-1");
    expect(store.getRefresh()).toBe("refresh-1");
  });

  it("maps login 403 to password change required", async () => {
    const client = createApiClient(memoryStore(), async () =>
      jsonResponse(403, { error: "Forbidden" }),
    );

    await expect(client.login("a@b.c", "Secret1!")).rejects.toBeInstanceOf(
      PasswordChangeRequiredError,
    );
  });

  it("refreshes once on 401 and retries", async () => {
    const store = memoryStore();
    store.setAccess("expired");
    store.setRefresh("refresh-old");

    const calls: string[] = [];
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      calls.push(`${init?.method ?? "GET"} ${path}`);

      if (path === "/api/refresh") {
        expect(authHeader(init)).toBe("Bearer refresh-old");
        return jsonResponse(200, { token: "access-2", refresh_token: "refresh-2" });
      }
      if (path === "/api/users") {
        const auth = authHeader(init);
        if (auth === "Bearer expired") {
          return jsonResponse(401, { error: "Unauthorized" });
        }
        expect(auth).toBe("Bearer access-2");
        return jsonResponse(200, {
          id: "1",
          email: "a@b.c",
          role: "junior",
          created_at: "",
          updated_at: "",
        });
      }
      throw new Error(`unexpected ${path}`);
    });

    const me = await client.me();
    expect(me.email).toBe("a@b.c");
    expect(store.getAccess()).toBe("access-2");
    expect(store.getRefresh()).toBe("refresh-2");
    expect(calls).toEqual(["GET /api/users", "POST /api/refresh", "GET /api/users"]);
  });

  it("shares one refresh across concurrent 401s", async () => {
    const store = memoryStore();
    store.setAccess("expired");
    store.setRefresh("refresh-old");

    let releaseRefresh: (() => void) | undefined;
    const holdRefresh = new Promise<void>((resolve) => {
      releaseRefresh = resolve;
    });
    const calls: string[] = [];
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      calls.push(`${init?.method ?? "GET"} ${path}`);

      if (path === "/api/refresh") {
        expect(authHeader(init)).toBe("Bearer refresh-old");
        await holdRefresh;
        return jsonResponse(200, { token: "access-2", refresh_token: "refresh-2" });
      }
      if (path === "/api/users") {
        const auth = authHeader(init);
        if (auth === "Bearer expired") {
          return jsonResponse(401, { error: "Unauthorized" });
        }
        expect(auth).toBe("Bearer access-2");
        return jsonResponse(200, {
          id: "1",
          email: "a@b.c",
          role: "junior",
          created_at: "",
          updated_at: "",
        });
      }
      throw new Error(`unexpected ${path}`);
    });

    const pending = Promise.all([client.me(), client.me()]);
    await vi.waitFor(() => {
      expect(calls.filter((call) => call === "POST /api/refresh")).toHaveLength(1);
    });
    releaseRefresh?.();
    const [first, second] = await pending;
    expect(first.email).toBe("a@b.c");
    expect(second.email).toBe("a@b.c");
    expect(store.getRefresh()).toBe("refresh-2");
    expect(calls.filter((call) => call === "POST /api/refresh")).toHaveLength(1);
  });

  it.each([429, 503])("preserves refresh credentials after a temporary %i", async (status) => {
    const store = memoryStore();
    store.setAccess("expired");
    store.setRefresh("valid-refresh");
    const client = createApiClient(store, async (input) =>
      String(input) === "/api/refresh"
        ? jsonResponse(status, { error: "Try later" })
        : jsonResponse(401, { error: "Unauthorized" }),
    );

    const sessionEnded = vi.fn();
    client.onSessionEnded(sessionEnded);

    await expect(client.me()).rejects.toMatchObject({ status });
    expect(store.getRefresh()).toBe("valid-refresh");
    expect(sessionEnded).not.toHaveBeenCalled();
  });

  it("preserves refresh credentials after a network error", async () => {
    const store = memoryStore();
    store.setRefresh("valid-refresh");
    const client = createApiClient(store, async (input) => {
      if (String(input) === "/api/refresh") throw new TypeError("Failed to fetch");
      return jsonResponse(401, { error: "Unauthorized" });
    });

    const sessionEnded = vi.fn();
    client.onSessionEnded(sessionEnded);

    await expect(client.me()).rejects.toThrow("Failed to fetch");
    expect(store.getRefresh()).toBe("valid-refresh");
    expect(sessionEnded).not.toHaveBeenCalled();
  });

  it("clears the session when refresh is unauthorized", async () => {
    const store = memoryStore();
    store.setAccess("expired");
    store.setRefresh("revoked-refresh");
    const client = createApiClient(store, async () => jsonResponse(401, { error: "Unauthorized" }));

    await expect(client.me()).rejects.toMatchObject({ status: 401 });
    expect(store.getRefresh()).toBeNull();
    expect(store.getAccess()).toBeNull();
  });

  it("reports the ended session once when refresh is unauthorized", async () => {
    const store = memoryStore();
    store.setAccess("expired");
    store.setRefresh("revoked-refresh");
    const client = createApiClient(store, async () => jsonResponse(401, { error: "Unauthorized" }));
    const sessionEnded = vi.fn();
    client.onSessionEnded(sessionEnded);

    await Promise.allSettled([client.me(), client.listTickets()]);
    await expect(client.me()).rejects.toMatchObject({ status: 401 });

    expect(sessionEnded).toHaveBeenCalledTimes(1);
  });

  it("stops reporting to an unsubscribed listener", async () => {
    const store = memoryStore();
    store.setRefresh("revoked-refresh");
    const client = createApiClient(store, async () => jsonResponse(401, { error: "Unauthorized" }));
    const sessionEnded = vi.fn();
    client.onSessionEnded(sessionEnded)();

    await expect(client.me()).rejects.toMatchObject({ status: 401 });
    expect(sessionEnded).not.toHaveBeenCalled();
  });

  it("revokes the refresh token on logout and clears the store", async () => {
    const store = memoryStore();
    store.setAccess("access");
    store.setRefresh("refresh-1");
    const calls: string[] = [];
    const client = createApiClient(store, async (input, init) => {
      calls.push(`${init?.method ?? "GET"} ${String(input)} ${authHeader(init)}`);
      return new Response(null, { status: 204 });
    });

    await client.logout();

    expect(calls).toEqual(["POST /api/revoke Bearer refresh-1"]);
    expect(store.getAccess()).toBeNull();
    expect(store.getRefresh()).toBeNull();
  });

  it("clears the store on logout even when revoke fails", async () => {
    const store = memoryStore();
    store.setAccess("access");
    store.setRefresh("refresh-1");
    const client = createApiClient(store, async () => {
      throw new TypeError("Failed to fetch");
    });

    await expect(client.logout()).rejects.toThrow("Failed to fetch");
    expect(store.getAccess()).toBeNull();
    expect(store.getRefresh()).toBeNull();
  });

  it("changes the password with snake_case fields and stores the new session", async () => {
    const store = memoryStore();
    let body: unknown;
    let auth: string | null = "unset";
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/users/change-password");
      expect(init?.method).toBe("POST");
      body = JSON.parse(String(init?.body));
      auth = authHeader(init);
      return jsonResponse(200, {
        token: "access-new",
        refresh_token: "refresh-new",
        user: { id: "1", email: "a@b.c", role: "client" },
      });
    });

    const session = await client.changePassword("a@b.c", "old-pass", "new-pass");

    expect(body).toEqual({ email: "a@b.c", old_password: "old-pass", new_password: "new-pass" });
    expect(auth).toBeNull();
    expect(session.user.email).toBe("a@b.c");
    expect(store.getAccess()).toBe("access-new");
    expect(store.getRefresh()).toBe("refresh-new");
  });

  it("surfaces API error text", async () => {
    const client = createApiClient(memoryStore(), async () =>
      jsonResponse(401, { error: "Incorrect email or password" }),
    );

    await expect(client.login("a@b.c", "nope")).rejects.toMatchObject({
      status: 401,
      message: "Incorrect email or password",
    } satisfies Partial<ApiError>);
  });

  it("lists tickets with limit and offset", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets?limit=25&offset=25");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(client.listTickets(25, 25)).resolves.toEqual([]);
  });

  it("lists tickets with a search query", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets?limit=25&offset=0&q=vpn");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(client.listTickets(25, 0, " vpn ")).resolves.toEqual([]);
  });

  it("lists tickets with assigned and suspended filters", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets?limit=25&offset=0&assigned=me&suspended=1");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(
      client.listTickets(25, 0, "", { assigned: "me", suspended: true }),
    ).resolves.toEqual([]);
  });

  it("lists tickets with the breached filter", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets?limit=25&offset=0&breached=1");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(client.listTickets(25, 0, "", { breached: true })).resolves.toEqual([]);
  });

  it("lists tickets with a non-default sort", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets?limit=25&offset=25&sort=sla");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(client.listTickets(25, 25, "", { sort: "sla" })).resolves.toEqual([]);
  });

  it("lists the five most recently updated tickets", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets?limit=5&offset=0&assigned=me&sort=updated");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(
      client.listTickets(5, 0, "", { assigned: "me", sort: "updated" }),
    ).resolves.toEqual([]);
  });

  it("lists tickets assigned to a technician id", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe(
        "/api/tickets?limit=25&offset=0&assigned=11111111-1111-1111-1111-111111111111&sort=updated",
      );
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(
      client.listTickets(25, 0, "", {
        assigned: "11111111-1111-1111-1111-111111111111",
        sort: "updated",
      }),
    ).resolves.toEqual([]);
  });

  it("lists tickets created by a user id", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe(
        "/api/tickets?limit=25&offset=0&user_id=11111111-1111-1111-1111-111111111111",
      );
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(
      client.listTickets(25, 0, "", { userId: "11111111-1111-1111-1111-111111111111" }),
    ).resolves.toEqual([]);
  });

  it("lists tickets with status, priority, and category", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe(
        "/api/tickets?limit=25&offset=0&assigned=none&priority=Critical&category=Hardware",
      );
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(
      client.listTickets(25, 0, "", {
        assigned: "none",
        priority: "Critical",
        category: "Hardware",
      }),
    ).resolves.toEqual([]);
  });

  it("fetches analytics overview", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/analytics/overview");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, {
        total_tickets: 1,
        open_tickets: 1,
        resolved_tickets: 0,
        in_progress_tickets: 0,
        sla_breach_rate: 0,
        workload: [{ id: "u1", email: "mid@ghost.local", active_tickets: 2 }],
      });
    });

    await expect(client.analyticsOverview()).resolves.toMatchObject({
      open_tickets: 1,
      workload: [{ id: "u1", active_tickets: 2 }],
    });
  });

  it("lists analytics overview for a non-default range", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/analytics/overview?range=7d");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, { total_tickets: 1, created: [], resolved: [] });
    });

    await expect(client.analyticsOverview("7d")).resolves.toMatchObject({ total_tickets: 1 });
  });

  it("creates a ticket with snake_case fields", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets");
      expect(init?.method).toBe("POST");
      expect(JSON.parse(String(init?.body))).toEqual({
        title: "Printer jam",
        description: "stuck",
        priority: "Low",
        category: "Hardware",
        subcategory: "Printer",
      });
      return jsonResponse(201, { id: "t1", title: "Printer jam" });
    });

    await expect(
      client.createTicket({
        title: "Printer jam",
        description: "stuck",
        priority: "Low",
        category: "Hardware",
        subcategory: "Printer",
      }),
    ).resolves.toMatchObject({ id: "t1" });
  });

  it("asks the API to suggest a category", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets/suggest-category");
      expect(init?.method).toBe("POST");
      expect(JSON.parse(String(init?.body))).toEqual({
        title: "Printer jam",
        description: "out of paper",
      });
      return jsonResponse(200, {
        category: "Hardware",
        subcategory: "Printer",
        category_confidence: 0.81,
        subcategory_confidence: 0.44,
      });
    });

    await expect(client.suggestCategory("Printer jam", "out of paper")).resolves.toEqual({
      category: "Hardware",
      subcategory: "Printer",
      category_confidence: 0.81,
      subcategory_confidence: 0.44,
    });
  });

  it("loads a ticket by id", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets/t1");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, { id: "t1", title: "Printer jam" });
    });

    await expect(client.getTicket("t1")).resolves.toMatchObject({ id: "t1" });
  });

  it("deletes a ticket", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets/t1/trash");
      expect(init?.method).toBe("PUT");
      return new Response(null, { status: 204 });
    });

    await expect(client.deleteTicket("t1")).resolves.toBeUndefined();
  });

  it("lists trash, restores, and permanently deletes", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      if (path.startsWith("/api/trash")) {
        expect(init?.method ?? "GET").toBe("GET");
        return jsonResponse(200, [{ id: "t1", deleted_at: "2026-09-01T00:00:00Z" }]);
      }
      if (path === "/api/tickets/t1/restore") {
        expect(init?.method).toBe("PUT");
        return jsonResponse(200, { id: "t1" });
      }
      expect(path).toBe("/api/tickets/t1/permanent");
      expect(init?.method).toBe("PUT");
      return new Response(null, { status: 204 });
    });

    await expect(client.listTrash()).resolves.toMatchObject([{ id: "t1" }]);
    await expect(client.restoreTicket("t1")).resolves.toMatchObject({ id: "t1" });
    await expect(client.deleteTicketForever("t1")).resolves.toBeUndefined();
  });

  it("lists trash with a search query", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/trash?limit=25&offset=0&q=vpn&assigned=me&sort=priority");
      expect(init?.method ?? "GET").toBe("GET");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, []);
    });

    await expect(
      client.listTrash(25, 0, " vpn ", { assigned: "me", sort: "priority" }),
    ).resolves.toEqual([]);
  });

  it("updates a ticket with a lifecycle PUT", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets/t1/assign");
      expect(init?.method).toBe("PUT");
      return jsonResponse(200, { id: "t1", assigned_to: "junior-1" });
    });

    await expect(client.updateTicket("t1", "assign")).resolves.toMatchObject({
      assigned_to: "junior-1",
    });
  });

  it("lists and creates comments", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      if (path === "/api/tickets/t1/comments" && (init?.method ?? "GET") === "GET") {
        return jsonResponse(200, []);
      }
      expect(path).toBe("/api/tickets/t1/comments");
      expect(init?.method).toBe("POST");
      expect(JSON.parse(String(init?.body))).toEqual({ content: "still jammed" });
      return jsonResponse(201, { id: "c1", content: "still jammed" });
    });

    await expect(client.listComments("t1")).resolves.toEqual([]);
    await expect(client.createComment("t1", "still jammed")).resolves.toMatchObject({
      id: "c1",
    });
  });

  it("lists and uploads attachments without a JSON content type", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const file = new File(["x"], "jam.jpg", { type: "image/jpeg" });
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      if (path === "/api/tickets/t1/attachments" && (init?.method ?? "GET") === "GET") {
        expect(authHeader(init)).toBe("Bearer tok");
        return jsonResponse(200, []);
      }
      expect(path).toBe("/api/tickets/t1/attachments");
      expect(init?.method).toBe("POST");
      expect(init?.body).toBeInstanceOf(FormData);
      expect((init?.body as FormData).get("attachment")).toBe(file);
      expect(contentType(init)).toBeNull();
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(201, { id: "a1", file_name: "jam.jpg" });
    });

    await expect(client.listAttachments("t1")).resolves.toEqual([]);
    await expect(client.uploadAttachment("t1", file)).resolves.toMatchObject({ id: "a1" });
  });

  it("fetches an attachment file as a blob", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/attachments/a1/file");
      expect(authHeader(init)).toBe("Bearer tok");
      return new Response("img", {
        status: 200,
        headers: { "Content-Type": "image/jpeg" },
      });
    });

    await expect(client.attachmentFile("a1")).resolves.toBeTruthy();
  });

  it("lists audit logs for a ticket", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets/t1/logs");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, [{ id: "l1", action: "TICKET_RESOLVED" }]);
    });

    await expect(client.listAuditLogs("t1")).resolves.toMatchObject([
      { id: "l1", action: "TICKET_RESOLVED" },
    ]);
  });

  it("lists pending handovers and responds", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      if (path === "/api/handovers/pending") {
        expect(authHeader(init)).toBe("Bearer tok");
        return jsonResponse(200, []);
      }
      expect(path).toBe("/api/handovers/h1/respond");
      expect(init?.method).toBe("POST");
      expect(JSON.parse(String(init?.body))).toEqual({ status: "Accepted" });
      return jsonResponse(200, { id: "h1", status: "Accepted" });
    });

    await expect(client.listPendingHandovers()).resolves.toEqual([]);
    await expect(client.respondHandover("h1", "Accepted")).resolves.toMatchObject({
      status: "Accepted",
    });
  });

  it("lists users and creates a handover", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      if (path === "/api/users/list") {
        expect(authHeader(init)).toBe("Bearer tok");
        return jsonResponse(200, [{ id: "u2", email: "mid@ghost.local", role: "mid" }]);
      }
      expect(path).toBe("/api/tickets/t1/handover");
      expect(init?.method).toBe("POST");
      expect(JSON.parse(String(init?.body))).toEqual({
        to_user: "u2",
        reason: "need backup",
      });
      return jsonResponse(201, { id: "h1", to_user: "u2" });
    });

    await expect(client.listUsers()).resolves.toMatchObject([{ id: "u2" }]);
    await expect(client.createHandover("t1", "u2", "need backup")).resolves.toMatchObject({
      id: "h1",
    });
  });

  it("force-assigns a ticket", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/tickets/t1/force_assign");
      expect(init?.method).toBe("PUT");
      expect(authHeader(init)).toBe("Bearer tok");
      expect(JSON.parse(String(init?.body))).toEqual({ assigned_to: "u2" });
      return jsonResponse(200, { id: "t1", assigned_to: "u2" });
    });

    await expect(client.forceAssignTicket("t1", "u2")).resolves.toMatchObject({
      assigned_to: "u2",
    });
  });

  it("loads technician stats and role limits", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(authHeader(init)).toBe("Bearer tok");
      if (String(input) === "/api/analytics/technician/u1") {
        return jsonResponse(200, { resolved_tickets: 3, active_tickets: 1 });
      }
      expect(String(input)).toBe("/api/role-limits");
      return jsonResponse(200, [{ role_name: "junior", max_concurrent_tickets: 5 }]);
    });

    await expect(client.technicianStats("u1")).resolves.toEqual({
      resolved_tickets: 3,
      active_tickets: 1,
    });
    await expect(client.roleLimits()).resolves.toMatchObject([
      { role_name: "junior", max_concurrent_tickets: 5 },
    ]);
  });

  it("loads technician stats for a non-default range", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/analytics/technician/u1?range=7d");
      expect(authHeader(init)).toBe("Bearer tok");
      return jsonResponse(200, { resolved_tickets: 3, active_tickets: 1, range: "7d" });
    });

    await expect(client.technicianStats("u1", "7d")).resolves.toMatchObject({ range: "7d" });
  });

  it("updates a role limit", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/role-limits/mid");
      expect(init?.method).toBe("PUT");
      expect(authHeader(init)).toBe("Bearer tok");
      expect(JSON.parse(String(init?.body))).toEqual({ limit: 8 });
      return jsonResponse(200, { role_name: "mid", max_concurrent_tickets: 8 });
    });

    await expect(client.updateRoleLimit("mid", 8)).resolves.toMatchObject({
      max_concurrent_tickets: 8,
    });
  });

  it("creates a user", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/users");
      expect(init?.method).toBe("POST");
      expect(authHeader(init)).toBe("Bearer tok");
      expect(JSON.parse(String(init?.body))).toEqual({
        email: "new@ghost.local",
        password: "Strong1!",
        role: "junior",
      });
      return jsonResponse(201, { id: "u9", email: "new@ghost.local", role: "junior" });
    });

    await expect(client.createUser("new@ghost.local", "Strong1!", "junior")).resolves.toMatchObject(
      {
        id: "u9",
        role: "junior",
      },
    );
  });

  it("updates a user role", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/users/u9/role");
      expect(init?.method).toBe("PUT");
      expect(authHeader(init)).toBe("Bearer tok");
      expect(JSON.parse(String(init?.body))).toEqual({ role: "junior" });
      return jsonResponse(200, { id: "u9", role: "junior" });
    });

    await expect(client.updateUserRole("u9", "junior")).resolves.toMatchObject({
      id: "u9",
      role: "junior",
    });
  });

  it("loads and updates SLA settings", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(authHeader(init)).toBe("Bearer tok");
      if (String(input) === "/api/sla") {
        return jsonResponse(200, [{ priority_level: "Critical", deadline_hours: 4 }]);
      }
      expect(String(input)).toBe("/api/sla/Critical");
      expect(init?.method).toBe("PUT");
      expect(JSON.parse(String(init?.body))).toEqual({ deadline_hours: 6 });
      return jsonResponse(200, { priority_level: "Critical", deadline_hours: 6 });
    });

    await expect(client.slaSettings()).resolves.toMatchObject([
      { priority_level: "Critical", deadline_hours: 4 },
    ]);
    await expect(client.updateSla("Critical", 6)).resolves.toMatchObject({
      deadline_hours: 6,
    });
  });

  it("loads and updates global settings", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(authHeader(init)).toBe("Bearer tok");
      if (String(input) === "/api/settings") {
        return jsonResponse(200, [{ key: "business_hours_start", value: "09:00" }]);
      }
      expect(String(input)).toBe("/api/settings/business_hours_start");
      expect(init?.method).toBe("PUT");
      expect(JSON.parse(String(init?.body))).toEqual({ value: "08:00" });
      return jsonResponse(200, { key: "business_hours_start", value: "08:00" });
    });

    await expect(client.globalSettings()).resolves.toMatchObject([
      { key: "business_hours_start", value: "09:00" },
    ]);
    await expect(client.updateSetting("business_hours_start", "08:00")).resolves.toMatchObject({
      value: "08:00",
    });
  });

  it("lists, creates, and deletes routing rules", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(authHeader(init)).toBe("Bearer tok");
      const path = String(input);
      if (path === "/api/routing-rules" && init?.method !== "POST" && init?.method !== "DELETE") {
        return jsonResponse(200, [{ id: "r1", category: "Hardware", subcategory: "Printer" }]);
      }
      if (path === "/api/routing-rules" && init?.method === "POST") {
        expect(JSON.parse(String(init?.body))).toEqual({
          category: "Software",
          subcategory: null,
          assigned_to: "u2",
        });
        return jsonResponse(201, { id: "r2", category: "Software", assigned_to: "u2" });
      }
      expect(path).toBe("/api/routing-rules/r1");
      expect(init?.method).toBe("DELETE");
      return new Response(null, { status: 204 });
    });

    await expect(client.routingRules()).resolves.toMatchObject([{ id: "r1" }]);
    await expect(client.createRoutingRule("Software", "u2", null)).resolves.toMatchObject({
      id: "r2",
    });
    await expect(client.deleteRoutingRule("r1")).resolves.toBeUndefined();
  });

  it("lists, creates, and deletes VIP routes", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(authHeader(init)).toBe("Bearer tok");
      const path = String(input);
      if (path === "/api/vip-routing" && init?.method !== "POST" && init?.method !== "DELETE") {
        return jsonResponse(200, [{ id: "v1", client_id: "c1", technician_id: "t1" }]);
      }
      if (path === "/api/vip-routing" && init?.method === "POST") {
        expect(JSON.parse(String(init?.body))).toEqual({
          client_id: "c1",
          technician_id: "t1",
        });
        return jsonResponse(201, { id: "v2", client_id: "c1", technician_id: "t1" });
      }
      expect(path).toBe("/api/vip-routing/v1");
      expect(init?.method).toBe("DELETE");
      return new Response(null, { status: 204 });
    });

    await expect(client.vipRoutings()).resolves.toMatchObject([{ id: "v1" }]);
    await expect(client.createVipRouting("c1", "t1")).resolves.toMatchObject({ id: "v2" });
    await expect(client.deleteVipRouting("v1")).resolves.toBeUndefined();
  });

  it("lists all pending handovers and admin-resolves them", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      const path = String(input);
      if (path === "/api/handovers/all") {
        expect(authHeader(init)).toBe("Bearer tok");
        return jsonResponse(200, [{ id: "h1", status: "Pending" }]);
      }
      expect(path).toBe("/api/handovers/h1/admin_resolve");
      expect(init?.method).toBe("PUT");
      expect(JSON.parse(String(init?.body))).toEqual({ action: "cancel" });
      return jsonResponse(200, { id: "h1", status: "Cancelled" });
    });

    await expect(client.listAllHandovers()).resolves.toMatchObject([{ id: "h1" }]);
    await expect(client.resolveHandover("h1", "cancel")).resolves.toMatchObject({
      status: "Cancelled",
    });
  });

  it("admin-reassigns a pending handover", async () => {
    const store = memoryStore();
    store.setAccess("tok");
    const client = createApiClient(store, async (input, init) => {
      expect(String(input)).toBe("/api/handovers/h1/admin_resolve");
      expect(init?.method).toBe("PUT");
      expect(authHeader(init)).toBe("Bearer tok");
      expect(JSON.parse(String(init?.body))).toEqual({
        action: "reassign",
        target_user_id: "u3",
      });
      return jsonResponse(200, { id: "h1", status: "Cancelled" });
    });

    await expect(client.resolveHandover("h1", "reassign", "u3")).resolves.toMatchObject({
      status: "Cancelled",
    });
  });
});

function contentType(init?: RequestInit): string | null {
  const headers = init?.headers;
  if (!headers) {
    return null;
  }
  if (headers instanceof Headers) {
    return headers.get("Content-Type");
  }
  if (Array.isArray(headers)) {
    const found = headers.find(([key]) => key.toLowerCase() === "content-type");
    return found?.[1] ?? null;
  }
  return headers["Content-Type"] ?? headers["content-type"] ?? null;
}
