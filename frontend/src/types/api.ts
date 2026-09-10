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
};

export type AnalyticsOverview = {
  total_tickets: number;
  open_tickets: number;
  resolved_tickets: number;
  in_progress_tickets: number;
  sla_breach_rate: number;
};

export type CategorySuggestion = {
  category: string;
  subcategory?: string | null;
};
