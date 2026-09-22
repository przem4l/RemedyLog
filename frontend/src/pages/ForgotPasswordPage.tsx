import { useState, type FormEvent } from "react";
import { Link, Navigate } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";

export function ForgotPasswordPage() {
  const { user, ready, client } = useAuth();
  const [email, setEmail] = useState("");
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [resetToken, setResetToken] = useState("");
  const [busy, setBusy] = useState(false);

  if (!ready) {
    return null;
  }
  if (user) {
    return <Navigate to="/" replace />;
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setError("");
    setMessage("");
    setResetToken("");
    setBusy(true);
    try {
      const result = await client.forgotPassword(email);
      setMessage(result.message);
      setResetToken(result.reset_token ?? "");
    } catch (err) {
      if (err instanceof ApiError && err.status === 429) {
        setError("Wait a moment, then try again.");
      } else if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError("Something went wrong.");
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="page">
      <h1 className="brand">RemedyLog</h1>
      <form onSubmit={(event) => void onSubmit(event)}>
        {error ? <p className="error">{error}</p> : null}
        {message ? <p className="muted">{message}</p> : null}
        <label className="field">
          <span>Email</span>
          <input
            type="email"
            autoComplete="username"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            required
          />
        </label>
        <button className="pill" type="submit" disabled={busy}>
          Send reset link
        </button>
      </form>
      {resetToken ? (
        <p className="muted" style={{ marginTop: "1.5rem" }}>
          No mail server in this environment.
          <br />
          <Link className="link" to={`/reset-password?token=${encodeURIComponent(resetToken)}`}>
            Continue to reset password
          </Link>
        </p>
      ) : null}
      <p className="muted" style={{ marginTop: "1.5rem" }}>
        <Link className="link" to="/login">
          Back to sign in
        </Link>
      </p>
    </main>
  );
}
