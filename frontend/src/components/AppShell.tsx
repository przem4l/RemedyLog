import { Navigate, Outlet } from "react-router";

import { useAuth } from "../auth/AuthProvider";
import { Dock } from "./Dock";

export function AppShell() {
  const { user, ready } = useAuth();

  if (!ready) {
    return null;
  }
  if (!user) {
    return <Navigate to="/login" replace />;
  }

  return (
    <div className="shell">
      <Dock role={user.role} />
      <div className="shell-main">
        <Outlet />
      </div>
    </div>
  );
}
