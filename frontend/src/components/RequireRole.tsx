import { Navigate } from "react-router";
import type { ReactNode } from "react";

import { useAuth } from "../auth/AuthProvider";
import { can, type Role } from "../rbac";

export function RequireRole({ min, children }: { min: Role; children: ReactNode }) {
  const { user } = useAuth();
  if (!user || !can(user.role, min)) {
    return <Navigate to="/" replace />;
  }
  return children;
}
