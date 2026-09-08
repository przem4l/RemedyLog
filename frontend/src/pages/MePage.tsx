import { useAuth } from "../auth/AuthProvider";

export function MePage() {
  const { user, signOut } = useAuth();

  if (!user) {
    return null;
  }

  return (
    <main className="page page-app">
      <h1 className="brand">Me</h1>
      <p>{user.email}</p>
      <p className="meta">{user.role}</p>
      <button className="pill" type="button" style={{ marginTop: "2rem" }} onClick={() => void signOut()}>
        Sign out
      </button>
    </main>
  );
}
