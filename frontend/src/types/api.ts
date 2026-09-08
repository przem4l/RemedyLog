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
