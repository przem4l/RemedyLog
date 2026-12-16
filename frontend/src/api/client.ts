import type {
  AnalyticsOverview,
  Attachment,
  AuditLog,
  CategorySuggestion,
  Comment,
  ErrorBody,
  ForgotPasswordResponse,
  GlobalSetting,
  PasswordPolicy,
  Handover,
  HandoverAdminAction,
  HandoverResponse,
  RoleLimit,
  RoutingRule,
  SessionResponse,
  SLASetting,
  TechnicianStats,
  Ticket,
  User,
  VIPRouting,
} from "../types/api";
import type { TicketLifecycleId } from "../tickets/actions";
import type { TicketListFilter } from "../tickets/metrics";

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

export class PasswordChangeRequiredError extends ApiError {
  constructor() {
    super(403, "PASSWORD_CHANGE_REQUIRED");
    this.name = "PasswordChangeRequiredError";
  }
}

export type TokenStore = {
  getAccess: () => string | null;
  setAccess: (token: string | null) => void;
  getRefresh: () => string | null;
  setRefresh: (token: string | null) => void;
  clear: () => void;
};

type RequestOptions = RequestInit & {
  skipAuth?: boolean;
  skipRefresh?: boolean;
};

export function apiUrl(path: string, base = ""): string {
  return `${base.replace(/\/$/, "")}${path}`;
}

function ticketListParams(
  limit: number,
  offset: number,
  q: string,
  filter: TicketListFilter,
): URLSearchParams {
  const params = new URLSearchParams({
    limit: String(limit),
    offset: String(offset),
  });
  const query = q.trim();
  if (query) {
    params.set("q", query);
  }
  if (filter.assigned && filter.assigned !== "any") {
    params.set("assigned", filter.assigned);
  }
  if (filter.userId) {
    params.set("user_id", filter.userId);
  }
  if (filter.suspended) {
    params.set("suspended", "1");
  }
  if (filter.breached) {
    params.set("breached", "1");
  }
  if (filter.sort && filter.sort !== "newest") {
    params.set("sort", filter.sort);
  }
  if (filter.status) {
    params.set("status", filter.status);
  }
  if (filter.priority) {
    params.set("priority", filter.priority);
  }
  if (filter.category) {
    params.set("category", filter.category);
  }
  return params;
}

export function createApiClient(
  store: TokenStore,
  fetchImpl: typeof fetch = fetch,
  apiBase = import.meta.env.VITE_API_URL ?? "",
) {
  async function parseError(res: Response): Promise<ApiError> {
    let message = res.statusText;
    try {
      const body = (await res.json()) as ErrorBody;
      if (body.error) {
        message = body.error;
      }
    } catch {
      // keep status text
    }
    return new ApiError(res.status, message);
  }

  function applySession(session: SessionResponse): SessionResponse {
    store.setAccess(session.token);
    store.setRefresh(session.refresh_token);
    return session;
  }

  let refreshInFlight: Promise<boolean> | null = null;
  const sessionEndedListeners = new Set<() => void>();

  function onSessionEnded(listener: () => void): () => void {
    sessionEndedListeners.add(listener);
    return () => {
      sessionEndedListeners.delete(listener);
    };
  }

  async function refreshSession(): Promise<boolean> {
    if (!refreshInFlight) {
      refreshInFlight = rotateRefresh().finally(() => {
        refreshInFlight = null;
      });
    }
    return refreshInFlight;
  }

  async function rotateRefresh(): Promise<boolean> {
    const refresh = store.getRefresh();
    if (!refresh) {
      return false;
    }

    const res = await fetchImpl(apiUrl("/api/refresh", apiBase), {
      method: "POST",
      headers: { Authorization: `Bearer ${refresh}` },
    });
    if (!res.ok) {
      if (res.status === 401) {
        store.clear();
        for (const listener of sessionEndedListeners) {
          listener();
        }
        return false;
      }
      throw await parseError(res);
    }

    const body = (await res.json()) as { token: string; refresh_token: string };
    store.setAccess(body.token);
    store.setRefresh(body.refresh_token);
    return true;
  }

  async function send(path: string, options: RequestOptions = {}): Promise<Response> {
    const headers = new Headers(options.headers);
    if (options.body && !(options.body instanceof FormData) && !headers.has("Content-Type")) {
      headers.set("Content-Type", "application/json");
    }

    const access = store.getAccess();
    if (!options.skipAuth && access) {
      headers.set("Authorization", `Bearer ${access}`);
    }

    const res = await fetchImpl(apiUrl(path, apiBase), { ...options, headers });
    if (res.status === 401 && !options.skipAuth && !options.skipRefresh) {
      const ok = await refreshSession();
      if (ok) {
        return send(path, { ...options, skipRefresh: true });
      }
    }
    if (!res.ok) {
      throw await parseError(res);
    }
    return res;
  }

  async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
    const res = await send(path, options);
    if (res.status === 204) {
      return undefined as T;
    }
    return (await res.json()) as T;
  }

  async function requestBlob(path: string, options: RequestOptions = {}): Promise<Blob> {
    const res = await send(path, options);
    return res.blob();
  }

  let policyCache: PasswordPolicy | null = null;
  let policyInflight: Promise<PasswordPolicy> | null = null;

  async function passwordPolicy(): Promise<PasswordPolicy> {
    if (policyCache) {
      return policyCache;
    }
    if (!policyInflight) {
      policyInflight = request<PasswordPolicy>("/api/password-policy", {
        skipAuth: true,
        skipRefresh: true,
      })
        .then((policy) => {
          policyCache = policy;
          return policy;
        })
        .finally(() => {
          policyInflight = null;
        });
    }
    return policyInflight;
  }

  return {
    async login(email: string, password: string): Promise<SessionResponse> {
      try {
        const session = await request<SessionResponse>("/api/login", {
          method: "POST",
          skipAuth: true,
          skipRefresh: true,
          body: JSON.stringify({ email, password }),
        });
        return applySession(session);
      } catch (err) {
        if (err instanceof ApiError && err.status === 403) {
          throw new PasswordChangeRequiredError();
        }
        throw err;
      }
    },

    async changePassword(
      email: string,
      oldPassword: string,
      newPassword: string,
    ): Promise<SessionResponse> {
      const session = await request<SessionResponse>("/api/users/change-password", {
        method: "POST",
        skipAuth: true,
        skipRefresh: true,
        body: JSON.stringify({
          email,
          old_password: oldPassword,
          new_password: newPassword,
        }),
      });
      return applySession(session);
    },

    passwordPolicy,

    onSessionEnded,

    async forgotPassword(email: string): Promise<ForgotPasswordResponse> {
      return request<ForgotPasswordResponse>("/api/users/forgot-password", {
        method: "POST",
        skipAuth: true,
        skipRefresh: true,
        body: JSON.stringify({ email }),
      });
    },

    async resetPassword(token: string, newPassword: string): Promise<SessionResponse> {
      const session = await request<SessionResponse>("/api/users/reset-password", {
        method: "POST",
        skipAuth: true,
        skipRefresh: true,
        body: JSON.stringify({
          token,
          new_password: newPassword,
        }),
      });
      return applySession(session);
    },

    async me(): Promise<User> {
      return request<User>("/api/users");
    },

    async listTickets(
      limit = 25,
      offset = 0,
      q = "",
      filter: TicketListFilter = {},
    ): Promise<Ticket[]> {
      return request<Ticket[]>(`/api/tickets?${ticketListParams(limit, offset, q, filter)}`);
    },

    async analyticsOverview(range = ""): Promise<AnalyticsOverview> {
      const params = new URLSearchParams();
      if (range && range !== "14d") {
        params.set("range", range);
      }
      const query = params.toString();
      return request<AnalyticsOverview>(`/api/analytics/overview${query ? `?${query}` : ""}`);
    },

    async technicianStats(id: string, range = ""): Promise<TechnicianStats> {
      const params = new URLSearchParams();
      if (range && range !== "14d") {
        params.set("range", range);
      }
      const query = params.toString();
      return request<TechnicianStats>(`/api/analytics/technician/${id}${query ? `?${query}` : ""}`);
    },

    async roleLimits(): Promise<RoleLimit[]> {
      return request<RoleLimit[]>("/api/role-limits");
    },

    async updateRoleLimit(role: string, limit: number): Promise<RoleLimit> {
      return request<RoleLimit>(`/api/role-limits/${role}`, {
        method: "PUT",
        body: JSON.stringify({ limit }),
      });
    },

    async slaSettings(): Promise<SLASetting[]> {
      return request<SLASetting[]>("/api/sla");
    },

    async updateSla(priority: string, deadlineHours: number): Promise<SLASetting> {
      return request<SLASetting>(`/api/sla/${priority}`, {
        method: "PUT",
        body: JSON.stringify({ deadline_hours: deadlineHours }),
      });
    },

    async globalSettings(): Promise<GlobalSetting[]> {
      return request<GlobalSetting[]>("/api/settings");
    },

    async updateSetting(key: string, value: string): Promise<GlobalSetting> {
      return request<GlobalSetting>(`/api/settings/${key}`, {
        method: "PUT",
        body: JSON.stringify({ value }),
      });
    },

    async routingRules(): Promise<RoutingRule[]> {
      return request<RoutingRule[]>("/api/routing-rules");
    },

    async createRoutingRule(
      category: string,
      assignedTo: string,
      subcategory: string | null,
    ): Promise<RoutingRule> {
      return request<RoutingRule>("/api/routing-rules", {
        method: "POST",
        body: JSON.stringify({
          category,
          subcategory,
          assigned_to: assignedTo,
        }),
      });
    },

    async deleteRoutingRule(id: string): Promise<void> {
      return request<void>(`/api/routing-rules/${id}`, { method: "DELETE" });
    },

    async vipRoutings(): Promise<VIPRouting[]> {
      return request<VIPRouting[]>("/api/vip-routing");
    },

    async createVipRouting(clientId: string, technicianId: string): Promise<VIPRouting> {
      return request<VIPRouting>("/api/vip-routing", {
        method: "POST",
        body: JSON.stringify({ client_id: clientId, technician_id: technicianId }),
      });
    },

    async deleteVipRouting(id: string): Promise<void> {
      return request<void>(`/api/vip-routing/${id}`, { method: "DELETE" });
    },

    async createTicket(input: {
      title: string;
      description: string;
      priority: string;
      category: string;
      subcategory?: string | null;
    }): Promise<Ticket> {
      return request<Ticket>("/api/tickets", {
        method: "POST",
        body: JSON.stringify({
          title: input.title,
          description: input.description,
          priority: input.priority,
          category: input.category,
          subcategory: input.subcategory || null,
        }),
      });
    },

    async suggestCategory(title: string, description: string): Promise<CategorySuggestion> {
      return request<CategorySuggestion>("/api/tickets/suggest-category", {
        method: "POST",
        body: JSON.stringify({ title, description }),
      });
    },

    async deleteTicket(id: string): Promise<void> {
      return request<void>(`/api/tickets/${id}/trash`, { method: "PUT" });
    },

    async restoreTicket(id: string): Promise<Ticket> {
      return request<Ticket>(`/api/tickets/${id}/restore`, { method: "PUT" });
    },

    async deleteTicketForever(id: string): Promise<void> {
      return request<void>(`/api/tickets/${id}/permanent`, { method: "PUT" });
    },

    async listTrash(
      limit = 25,
      offset = 0,
      q = "",
      filter: TicketListFilter = {},
    ): Promise<Ticket[]> {
      return request<Ticket[]>(`/api/trash?${ticketListParams(limit, offset, q, filter)}`);
    },

    async getTicket(id: string): Promise<Ticket> {
      return request<Ticket>(`/api/tickets/${id}`);
    },

    async updateTicket(id: string, action: TicketLifecycleId): Promise<Ticket> {
      return request<Ticket>(`/api/tickets/${id}/${action}`, { method: "PUT" });
    },

    async listUsers(): Promise<User[]> {
      return request<User[]>("/api/users/list");
    },

    async createUser(email: string, password: string, role: string): Promise<User> {
      return request<User>("/api/users", {
        method: "POST",
        body: JSON.stringify({ email, password, role }),
      });
    },

    async updateUserRole(id: string, role: string): Promise<User> {
      return request<User>(`/api/users/${id}/role`, {
        method: "PUT",
        body: JSON.stringify({ role }),
      });
    },

    async createHandover(ticketId: string, toUser: string, reason: string): Promise<Handover> {
      return request<Handover>(`/api/tickets/${ticketId}/handover`, {
        method: "POST",
        body: JSON.stringify({ to_user: toUser, reason }),
      });
    },

    async forceAssignTicket(id: string, assignedTo: string): Promise<Ticket> {
      return request<Ticket>(`/api/tickets/${id}/force_assign`, {
        method: "PUT",
        body: JSON.stringify({ assigned_to: assignedTo }),
      });
    },

    async listComments(ticketId: string): Promise<Comment[]> {
      return request<Comment[]>(`/api/tickets/${ticketId}/comments`);
    },

    async createComment(ticketId: string, content: string): Promise<Comment> {
      return request<Comment>(`/api/tickets/${ticketId}/comments`, {
        method: "POST",
        body: JSON.stringify({ content }),
      });
    },

    async listAttachments(ticketId: string): Promise<Attachment[]> {
      return request<Attachment[]>(`/api/tickets/${ticketId}/attachments`);
    },

    async uploadAttachment(ticketId: string, file: File): Promise<Attachment> {
      const body = new FormData();
      body.append("attachment", file);
      return request<Attachment>(`/api/tickets/${ticketId}/attachments`, {
        method: "POST",
        body,
      });
    },

    async attachmentFile(id: string): Promise<Blob> {
      return requestBlob(`/api/attachments/${id}/file`);
    },

    async listAuditLogs(ticketId: string): Promise<AuditLog[]> {
      return request<AuditLog[]>(`/api/tickets/${ticketId}/logs`);
    },

    async listPendingHandovers(): Promise<Handover[]> {
      return request<Handover[]>("/api/handovers/pending");
    },

    async respondHandover(id: string, status: HandoverResponse): Promise<Handover> {
      return request<Handover>(`/api/handovers/${id}/respond`, {
        method: "POST",
        body: JSON.stringify({ status }),
      });
    },

    async listAllHandovers(): Promise<Handover[]> {
      return request<Handover[]>("/api/handovers/all");
    },

    async resolveHandover(
      id: string,
      action: HandoverAdminAction,
      targetUserId?: string,
    ): Promise<Handover> {
      return request<Handover>(`/api/handovers/${id}/admin_resolve`, {
        method: "PUT",
        body: JSON.stringify(targetUserId ? { action, target_user_id: targetUserId } : { action }),
      });
    },

    async logout(): Promise<void> {
      const refresh = store.getRefresh();
      try {
        if (refresh) {
          await request<void>("/api/revoke", {
            method: "POST",
            skipAuth: true,
            skipRefresh: true,
            headers: { Authorization: `Bearer ${refresh}` },
          });
        }
      } finally {
        store.clear();
      }
    },

    request,
  };
}

export type ApiClient = ReturnType<typeof createApiClient>;
