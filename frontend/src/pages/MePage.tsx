import { useEffect, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { isPasswordValid, passwordUpdateError } from "../auth/password";
import { PasswordRequirements } from "../components/PasswordRequirements";
import { MetricStrip } from "../components/MetricStrip";
import { TicketRow } from "../components/TicketRow";
import { canViewTechnician, myTicketsPath, recentTicketsFilter } from "../me/access";
import { profileMetrics } from "../me/metrics";
import { can, formatRole } from "../rbac";
import type { RoleLimit, TechnicianStats, Ticket, User } from "../types/api";

export function MePage() {
  const { id } = useParams();
  const { user, client, signOut, updatePassword } = useAuth();
  const targetId = id ?? user?.id;
  const self = Boolean(user && targetId === user.id);
  const [stats, setStats] = useState<TechnicianStats | null>(null);
  const [limits, setLimits] = useState<RoleLimit[] | null>(null);
  const [profile, setProfile] = useState<User | null>(null);
  const [error, setError] = useState("");
  const [passwordError, setPasswordError] = useState("");
  const [flash, setFlash] = useState("");
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [recent, setRecent] = useState<Ticket[] | null>(null);
  const [recentError, setRecentError] = useState("");

  useEffect(() => {
    if (!user || !targetId) {
      return;
    }
    const viewer = user;
    const technicianId = targetId;
    let cancelled = false;

    async function load() {
      setError("");
      setStats(null);
      setLimits(null);
      setProfile(self ? viewer : null);
      if (!canViewTechnician(viewer, technicianId)) {
        setError("Access denied. Cannot view other technicians' stats.");
        return;
      }
      try {
        const nextStats = await client.technicianStats(technicianId);
        if (cancelled) {
          return;
        }
        setStats(nextStats);
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load stats.");
        }
        return;
      }
      if (!can(viewer.role, "junior")) {
        return;
      }
      try {
        const [nextLimits, users] = await Promise.all([
          client.roleLimits().catch(() => [] as RoleLimit[]),
          self ? Promise.resolve(null) : client.listUsers().catch(() => [] as User[]),
        ]);
        if (cancelled) {
          return;
        }
        setLimits(nextLimits);
        if (users) {
          setProfile(users.find((item) => item.id === technicianId) ?? null);
        }
      } catch {
        if (!cancelled) {
          setLimits([]);
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client, self, targetId, user]);

  useEffect(() => {
    if (!self || !user) {
      return;
    }
    const viewer = user;
    let cancelled = false;

    async function loadRecent() {
      setRecentError("");
      setRecent(null);
      try {
        const page = await client.listTickets(5, 0, "", recentTicketsFilter(viewer.role));
        if (!cancelled) {
          setRecent(page);
        }
      } catch (err) {
        if (!cancelled) {
          setRecentError(err instanceof ApiError ? err.message : "Couldn't load tickets.");
        }
      }
    }

    void loadRecent();
    return () => {
      cancelled = true;
    };
  }, [client, self, user]);

  async function onPasswordSubmit(event: FormEvent) {
    event.preventDefault();
    if (!user || busy) {
      return;
    }
    setPasswordError("");
    setFlash("");
    if (!isPasswordValid(newPassword)) {
      setPasswordError("New password does not meet the requirements.");
      return;
    }
    setBusy(true);
    try {
      await updatePassword(user.email, oldPassword, newPassword);
      setOldPassword("");
      setNewPassword("");
      setFlash("Password updated.");
    } catch (err) {
      setPasswordError(passwordUpdateError(err));
    } finally {
      setBusy(false);
    }
  }

  if (!user) {
    return null;
  }

  const role = profile?.role ?? (self ? user.role : "client");
  const metrics =
    stats === null ? null : profileMetrics(stats, role, can(role, "junior") ? limits : null);

  return (
    <main className="page page-app">
      <h1 className="brand">{self ? "Account" : (profile?.email ?? "Technician")}</h1>
      {error ? <p className="error">{error}</p> : null}
      {metrics ? <MetricStrip cells={metrics} /> : null}
      {!metrics && !error ? <p className="muted">Loading…</p> : null}
      {self ? (
        <>
          <p>{user.email}</p>
          <p className="meta">{formatRole(user.role)}</p>
          <p className="account-tickets">
            <Link className="link" to={myTicketsPath(user.role)}>
              My tickets
            </Link>
          </p>
          <section className="account-recent" aria-labelledby="account-recent-title">
            <h2 id="account-recent-title" className="section-title">
              Recent
            </h2>
            {recentError ? <p className="error">{recentError}</p> : null}
            {recent === null && !recentError ? <p className="muted">Loading…</p> : null}
            {recent && recent.length === 0 && !recentError ? (
              <p className="muted">
                No tickets yet{" "}
                {can(user.role, "junior") ? (
                  <Link className="link" to={myTicketsPath(user.role)}>
                    Queue
                  </Link>
                ) : (
                  <Link className="link" to="/tickets/new">
                    New ticket
                  </Link>
                )}
              </p>
            ) : null}
            {recent && recent.length > 0 ? (
              <ul className="ticket-list">
                {recent.map((ticket) => (
                  <li key={ticket.id}>
                    <TicketRow ticket={ticket} user={user} />
                  </li>
                ))}
              </ul>
            ) : null}
          </section>
          <details className="fold account-password">
            <summary>Password</summary>
            <div className="fold-body">
              {flash ? <p className="muted">{flash}</p> : null}
              {passwordError ? <p className="error">{passwordError}</p> : null}
              <form onSubmit={(event) => void onPasswordSubmit(event)}>
                <label className="field" htmlFor="account-old-password">
                  <span>Old password</span>
                  <input
                    id="account-old-password"
                    type="password"
                    autoComplete="current-password"
                    value={oldPassword}
                    onChange={(event) => setOldPassword(event.target.value)}
                    required
                  />
                </label>
                <label className="field" htmlFor="account-new-password">
                  <span>New password</span>
                  <input
                    id="account-new-password"
                    type="password"
                    autoComplete="new-password"
                    value={newPassword}
                    onChange={(event) => setNewPassword(event.target.value)}
                    required
                  />
                </label>
                <PasswordRequirements password={newPassword} />
                <button className="pill" type="submit" disabled={busy}>
                  Update
                </button>
              </form>
            </div>
          </details>
          <button className="pill account-sign-out" type="button" onClick={() => void signOut()}>
            Sign out
          </button>
        </>
      ) : profile ? (
        <p className="meta">{formatRole(profile.role)}</p>
      ) : null}
    </main>
  );
}
