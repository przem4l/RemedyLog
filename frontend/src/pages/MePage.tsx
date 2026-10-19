import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link, useParams, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { AnalyticsCharts } from "../analytics/AnalyticsCharts";
import { parseAnalyticsRange, writeAnalyticsRange } from "../analytics/range";
import { useAuth } from "../auth/AuthProvider";
import {
  isPasswordValid,
  passwordRequirementsMessage,
  passwordUpdateError,
} from "../auth/password";
import { PasswordRequirements } from "../components/PasswordRequirements";
import { MetricStrip } from "../components/MetricStrip";
import { TicketRow } from "../components/TicketRow";
import {
  canViewTechnician,
  myTicketsPath,
  profileAssignedFilter,
  recentTicketsFilter,
  splitAssignedTickets,
  technicianQueuePath,
} from "../me/access";
import { profileMetrics } from "../me/metrics";
import { can, formatRole } from "../rbac";
import type { RoleLimit, TechnicianStats, Ticket, User } from "../types/api";

const assignedPageSize = 25;

export function MePage() {
  const { id } = useParams();
  const { user, client, signOut, updatePassword } = useAuth();
  const [searchParams, setSearchParams] = useSearchParams();
  const range = useMemo(
    () => parseAnalyticsRange(new URLSearchParams(searchParams.toString())),
    [searchParams],
  );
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
  const [assigned, setAssigned] = useState<Ticket[] | null>(null);
  const [assignedError, setAssignedError] = useState("");
  const [assignedHasMore, setAssignedHasMore] = useState(false);
  const [assignedBusy, setAssignedBusy] = useState(false);

  useEffect(() => {
    if (!user || !targetId) {
      return;
    }
    const viewer = user;
    const technicianId = targetId;
    let cancelled = false;

    async function loadStats() {
      setError("");
      if (!canViewTechnician(viewer, technicianId)) {
        setStats(null);
        setError("Access denied. Cannot view other technicians' stats.");
        return;
      }
      try {
        const nextStats = await client.technicianStats(technicianId, range);
        if (!cancelled) {
          setStats(nextStats);
        }
      } catch (err) {
        if (!cancelled) {
          setStats(null);
          setError(err instanceof ApiError ? err.message : "Couldn't load stats.");
        }
      }
    }

    void loadStats();
    return () => {
      cancelled = true;
    };
  }, [client, range, targetId, user]);

  useEffect(() => {
    if (!user || !targetId) {
      return;
    }
    const viewer = user;
    const technicianId = targetId;
    let cancelled = false;

    async function loadProfile() {
      setLimits(null);
      setProfile(self ? viewer : null);
      setAssigned(null);
      setAssignedError("");
      setAssignedHasMore(false);
      if (!canViewTechnician(viewer, technicianId)) {
        return;
      }
      if (!self && can(viewer.role, "senior")) {
        try {
          const page = await client.listTickets(
            assignedPageSize,
            0,
            "",
            profileAssignedFilter(technicianId),
          );
          if (!cancelled) {
            setAssigned(page);
            setAssignedHasMore(page.length === assignedPageSize);
          }
        } catch (err) {
          if (!cancelled) {
            setAssignedError(err instanceof ApiError ? err.message : "Couldn't load tickets.");
            setAssigned([]);
          }
        }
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

    void loadProfile();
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

  async function loadMoreAssigned() {
    if (!user || !targetId || !assigned || assignedBusy || !assignedHasMore) {
      return;
    }
    setAssignedBusy(true);
    setAssignedError("");
    try {
      const page = await client.listTickets(
        assignedPageSize,
        assigned.length,
        "",
        profileAssignedFilter(targetId),
      );
      setAssigned([...assigned, ...page]);
      setAssignedHasMore(page.length === assignedPageSize);
    } catch (err) {
      setAssignedError(err instanceof ApiError ? err.message : "Couldn't load tickets.");
    } finally {
      setAssignedBusy(false);
    }
  }

  async function onPasswordSubmit(event: FormEvent) {
    event.preventDefault();
    if (!user || busy) {
      return;
    }
    setPasswordError("");
    setFlash("");
    if (!isPasswordValid(newPassword)) {
      setPasswordError(passwordRequirementsMessage);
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

  const role = profile?.role ?? (self ? user.role : "");
  const metrics =
    stats === null
      ? null
      : profileMetrics(stats, role || "junior", role && can(role, "junior") ? limits : null);
  const assignedSplit = assigned ? splitAssignedTickets(assigned) : null;
  const showCharts = Boolean(stats && can(user.role, "junior"));

  function setRange(next: typeof range) {
    setSearchParams(writeAnalyticsRange(next));
  }

  const charts = showCharts ? (
    <AnalyticsCharts
      range={range}
      onRangeChange={setRange}
      created={stats?.created ?? []}
      resolved={stats?.resolved ?? []}
      bottlenecks={stats?.bottlenecks ?? []}
      volumeCaption="Assigned tickets. Resolved is Solved, Client Approved, or Closed by updated time."
      categoryCaption="Assigned tickets in the selected range, trash excluded."
      headingPrefix="account"
    />
  ) : null;

  return (
    <main className="page page-app">
      <h1 className="queue-title">{self ? "Account" : (profile?.email ?? "Technician")}</h1>
      {error ? <p className="error">{error}</p> : null}
      {self ? (
        <>
          {metrics ? (
            <div className="analytics-metrics">
              <MetricStrip cells={metrics} />
            </div>
          ) : null}
          {!metrics && !error ? <p className="muted">Loading…</p> : null}
          <p className="ticket-title">{user.email}</p>
          <p className="ticket-meta">{formatRole(user.role)}</p>
          {charts}
          <p className="account-tickets">
            <Link className="link" to={myTicketsPath(user.role)}>
              My tickets
            </Link>
          </p>
          <section className="account-recent" aria-labelledby="account-recent-title">
            <h2 id="account-recent-title" className="ticket-section">
              Recent
            </h2>
            {recentError ? <p className="error">{recentError}</p> : null}
            {recent === null && !recentError ? <p className="muted">Loading…</p> : null}
            {recent && recent.length === 0 && !recentError ? (
              <p className="queue-empty muted">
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
          <details className="fold settings-fold account-password">
            <summary>Password</summary>
            <div className="fold-body">
              {flash ? <p className="muted">{flash}</p> : null}
              {passwordError ? <p className="error">{passwordError}</p> : null}
              <form className="settings-form" onSubmit={(event) => void onPasswordSubmit(event)}>
                <div className="ticket-panel">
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
                </div>
                <button className="pill ticket-create-submit" type="submit" disabled={busy}>
                  Update
                </button>
              </form>
            </div>
          </details>
          <button
            className="pill pill-inline account-sign-out"
            type="button"
            onClick={() => void signOut()}
          >
            Sign out
          </button>
        </>
      ) : !error ? (
        <>
          <section className="analytics-section" aria-labelledby="account-overview-title">
            <h2 id="account-overview-title" className="ticket-section">
              Overview
            </h2>
            {metrics ? (
              <div className="analytics-metrics">
                <MetricStrip cells={metrics} />
              </div>
            ) : (
              <p className="muted">Loading…</p>
            )}
            {profile ? <p className="ticket-meta">{formatRole(profile.role)}</p> : null}
            <p className="muted">
              Assigned tickets, including paused. Resolved is Solved, Client Approved, or Closed.
            </p>
          </section>
          {charts}
          <section
            className="analytics-section account-recent"
            aria-labelledby="account-assigned-title"
          >
            <div className="analytics-section-title">
              <SectionHeading
                id="account-assigned-title"
                label="Assigned"
                count={assignedSplit?.active.length}
              />
              {targetId ? (
                <Link className="link" to={technicianQueuePath(targetId)}>
                  Open in queue
                </Link>
              ) : null}
            </div>
            {assignedError ? <p className="error">{assignedError}</p> : null}
            {assigned === null && !assignedError ? <p className="muted">Loading…</p> : null}
            {assigned && assigned.length === 0 && !assignedError ? (
              <p className="queue-empty muted">No assigned tickets.</p>
            ) : null}
            {assignedSplit && assigned && assigned.length > 0 ? (
              <ProfileTicketList
                tickets={assignedSplit.active}
                empty="No assigned tickets."
                user={user}
              />
            ) : null}
          </section>
          {assigned && assigned.length > 0 ? (
            <section
              className="analytics-section account-recent"
              aria-labelledby="account-resolved-title"
            >
              <div className="analytics-section-title">
                <SectionHeading
                  id="account-resolved-title"
                  label="Resolved"
                  count={assignedSplit?.resolved.length}
                />
              </div>
              {assignedSplit && assigned && assigned.length > 0 ? (
                <ProfileTicketList
                  tickets={assignedSplit.resolved}
                  empty="No resolved tickets."
                  user={user}
                />
              ) : null}
            </section>
          ) : null}
          {assignedHasMore ? (
            <button
              className="pill pill-inline"
              type="button"
              disabled={assignedBusy}
              onClick={() => void loadMoreAssigned()}
            >
              Load more
            </button>
          ) : null}
        </>
      ) : null}
    </main>
  );
}

function SectionHeading({ id, label, count }: { id: string; label: string; count?: number }) {
  return (
    <h2 id={id} className="ticket-section">
      {count === undefined ? label : `${label} · Total: ${count}`}
    </h2>
  );
}

function ProfileTicketList({
  tickets,
  empty,
  user,
}: {
  tickets: Ticket[];
  empty: string;
  user: { id: string; role: string };
}) {
  if (tickets.length === 0) {
    return <p className="queue-empty muted">{empty}</p>;
  }
  return (
    <ul className="ticket-list">
      {tickets.map((ticket) => (
        <li key={ticket.id}>
          <TicketRow ticket={ticket} user={user} />
        </li>
      ))}
    </ul>
  );
}
