export type User = {
  id: string;
  created_at: string;
  updated_at: string;
  email: string;
  role: string;
};

export type SessionResponse = {
  token: string;
  refresh_token: string;
  user: User;
};

export type ForgotPasswordResponse = {
  message: string;
};

export type PasswordPolicyRule = {
  id: string;
  label: string;
  min_length?: number;
  pattern?: string;
};

export type PasswordPolicy = {
  min_length: number;
  rules: PasswordPolicyRule[];
};

export type ErrorBody = {
  error: string;
};

export type Ticket = {
  id: string;
  created_at: string;
  updated_at: string;
  title: string;
  description: string;
  status: string;
  user_id: string;
  category: string;
  subcategory: string | null;
  priority: string;
  sla_deadline?: string;
  assigned_to?: string;
  is_suspended: boolean;
  deleted_at?: string;
  purge_at?: string;
};

export type WorkloadRow = {
  id: string;
  email: string;
  active_tickets: number;
};

export type SlaAssigneeRow = {
  id: string;
  email: string;
  cap: number;
  active_tickets: number;
  breached: number;
  at_risk: number;
  paused: number;
};

export type InboxPriorityCount = {
  priority: string;
  ticket_count: number;
};

export type InboxTicketRow = {
  id: string;
  title: string;
  priority: string;
  created_at: string;
};

export type InboxSnapshot = {
  total: number;
  by_priority: InboxPriorityCount[];
  oldest: InboxTicketRow[];
};

export type AnalyticsBucket = {
  t: string;
  count: number;
};

export type BottleneckRow = {
  category: string;
  subcategory?: string | null;
  ticket_count: number;
};

export type AnalyticsOverview = {
  total_tickets: number;
  open_tickets: number;
  resolved_tickets: number;
  in_progress_tickets: number;
  sla_breach_rate: number;
  workload?: WorkloadRow[];
  sla_by_assignee?: SlaAssigneeRow[];
  inbox?: InboxSnapshot;
  bottlenecks?: BottleneckRow[];
  range?: string;
  created?: AnalyticsBucket[];
  resolved?: AnalyticsBucket[];
};

export type TechnicianStats = {
  resolved_tickets: number;
  active_tickets: number;
  range?: string;
  created?: AnalyticsBucket[];
  resolved?: AnalyticsBucket[];
  bottlenecks?: BottleneckRow[];
};

export type RoleLimit = {
  role_name: string;
  max_concurrent_tickets: number;
  updated_at: string;
};

export type SLASetting = {
  priority_level: string;
  deadline_hours: number;
  updated_at: string;
};

export type GlobalSetting = {
  key: string;
  value: string;
  updated_at: string;
};

export type RoutingRule = {
  id: string;
  assigned_to: string;
  created_at: string;
  category: string;
  subcategory: string | null;
};

export type VIPRouting = {
  id: string;
  client_id: string;
  technician_id: string;
  created_at: string;
};

export type CategorySuggestion = {
  category: string;
  subcategory?: string | null;
  category_confidence?: number;
  subcategory_confidence?: number | null;
};

export type Comment = {
  id: string;
  ticket_id: string;
  user_id: string;
  content: string;
  created_at: string;
};

export type Attachment = {
  id: string;
  ticket_id: string;
  user_id: string;
  file_name: string;
  file_url: string;
  mime_type: string;
  size_bytes: number;
  created_at: string;
};

export type AuditLog = {
  id: string;
  ticket_id: string;
  user_id: string;
  action: string;
  created_at: string;
};

export type Handover = {
  id: string;
  ticket_id: string;
  from_user: string;
  to_user: string;
  status: string;
  reason: string | null;
  created_at: string;
  updated_at: string;
};

export type HandoverResponse = "Accepted" | "Rejected";

export type HandoverAdminAction = "accept" | "cancel" | "reassign";
