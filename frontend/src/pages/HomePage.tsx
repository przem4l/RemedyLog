import { Navigate } from "react-router";

import { useAuth } from "../auth/AuthProvider";

export function HomePage() {
  const { user, ready, signOut } = useAuth();

  if (!ready) {
    return null;
  }
  if (!user) {
    return <Navigate to="/login" replace />;
  }

  return (
    <main className="page">
      <h1 className="brand">RemedyLog</h1>
      <p>{user.email}</p>
      <p className="meta">{user.role}</p>
      <button
        className="pill"
        type="button"
        style={{ marginTop: "2rem" }}
        onClick={() => void signOut()}
      >
        Sign out
      </button>
    </main>
  );
}
