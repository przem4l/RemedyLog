import { useEffect, useId, useMemo, useState, type FormEvent } from "react";
import { Link, useLocation, useParams, useSearchParams } from "react-router";

import { fieldErrorProps } from "../a11y";
import { ApiError } from "../api/client";
import { AnalyticsCharts } from "../analytics/AnalyticsCharts";
import { parseAnalyticsRange, writeAnalyticsRange } from "../analytics/range";
import { useAuth } from "../auth/AuthProvider";
import {
  isPasswordValid,
  passwordRequirementsMessage,
  passwordUpdateError,
  usePasswordPolicy,
} from "../auth/password";
import { MetricStrip } from "../components/MetricStrip";
import { PasswordRequirements } from "../components/PasswordRequirements";
import { SettingsActions } from "../components/SettingsActions";
import { TicketRow } from "../components/TicketRow";
import {
  accountHubItems,
  canViewTechnician,
  profileAssignedFilter,
  splitAssignedTickets,
  technicianQueuePath,
} from "../me/access";
import { profileMetrics } from "../me/metrics";
import { can, formatRole } from "../rbac";
import type { RoleLimit, TechnicianStats, Ticket, User } from "../types/api";

const assignedPageSize = 25;

export function MePage() {
  const { id } = useParams();
  const location = useLocation();
  const { user, client, signOut, updatePassword } = useAuth();
  const [searchParams, setSearchParams] = useSearchParams();
  const range = useMemo(
    () => parseAnalyticsRange(new URLSearchParams(searchParams.toString())),
    [searchParams],
  );
  const targetId = id ?? user?.id;
  const self = Boolean(user && targetId === user.id);
  const section =
    !id && location.pathname === "/account/password"
      ? "password"
      : !id && location.pathname === "/account/activity"
        ? "activity"
        : "hub";
  const [stats, setStats] = useState<TechnicianStats | null>(null);
  const [limits, setLimits] = useState<RoleLimit[] | null>(null);
  const [profile, setProfile] = useState<User | null>(null);
  const [error, setError] = useState("");
  const [passwordError, setPasswordError] = useState("");
  const [flash, setFlash] = useState("");
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [assigned, setAssigned] = useState<Ticket[] | null>(null);
  const [assignedError, setAssignedError] = useState("");
  const [assignedHasMore, setAssignedHasMore] = useState(false);
  const [assignedBusy, setAssignedBusy] = useState(false);
  const policy = usePasswordPolicy();
  const passwordErrorId = useId();
  const passwordRulesId = useId();

  useEffect(() => {
    if (!user || !targetId || section === "password") {
      return;
    }
    if (self && section === "hub" && !can(user.role, "junior")) {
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
  }, [client, range, section, self, targetId, user]);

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
    if (!isPasswordValid(newPassword, policy)) {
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
  const hubItems = accountHubItems(user.role);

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

  if (self && section === "password") {
    return (
      <main className="page page-app">
        <div className="page-col">
          <h1 className="queue-title">Password</h1>
          {flash ? (
            <p className="muted" role="status">
              {flash}
            </p>
          ) : null}
          {passwordError ? (
            <p className="error" role="alert" id={passwordErrorId}>
              {passwordError}
            </p>
          ) : null}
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
                  {...fieldErrorProps(
                    passwordErrorId,
                    passwordError === passwordRequirementsMessage,
                    passwordRulesId,
                  )}
                  value={newPassword}
                  onChange={(event) => setNewPassword(event.target.value)}
                  required
                />
              </label>
              <PasswordRequirements id={passwordRulesId} password={newPassword} />
            </div>
            <SettingsActions backTo="/account" backLabel="Back to account">
              <button className="pill ticket-create-submit" type="submit" disabled={busy}>
                Update
              </button>
            </SettingsActions>
          </form>
        </div>
      </main>
    );
  }

  if (self && section === "activity") {
    return (
      <main className="page page-app">
        <h1 className="queue-title">Activity</h1>
        {error ? (
          <p className="error" role="alert">
            {error}
          </p>
        ) : null}
        {!can(user.role, "junior") ? (
          <p className="section-empty muted">Activity is for technicians.</p>
        ) : (
          <>
            {metrics ? (
              <div className="analytics-metrics">
                <MetricStrip cells={metrics} />
              </div>
            ) : null}
            {!metrics && !error ? (
              <p className="muted" role="status">
                Loading…
              </p>
            ) : null}
            {charts}
          </>
        )}
        <SettingsActions backTo="/account" backLabel="Back to account" />
      </main>
    );
  }

  if (self) {
    return (
      <main className="page page-app">
        <h1 className="queue-title">Account</h1>
        <section className="account-section" aria-labelledby="account-profile-title">
          <h2 id="account-profile-title" className="ticket-section">
            Profile
          </h2>
          <ProfileFacts email={user.email} role={user.role} />
        </section>
        {can(user.role, "junior") ? (
          <section className="account-section" aria-labelledby="account-workload-title">
            <h2 id="account-workload-title" className="ticket-section">
              Workload
            </h2>
            <p className="muted">Assigned work on this account.</p>
            {error ? (
              <p className="error" role="alert">
                {error}
              </p>
            ) : null}
            {metrics ? <MetricStrip cells={metrics} /> : null}
            {!metrics && !error ? (
              <p className="muted" role="status">
                Loading…
              </p>
            ) : null}
          </section>
        ) : null}
        <section className="account-section" aria-labelledby="account-pages-title">
          <h2 id="account-pages-title" className="ticket-section">
            Pages
          </h2>
          <ul className="ticket-list settings-hub account-hub">
            {hubItems.map((item) => (
              <li key={item.id}>
                <Link to={item.to} className="ticket-row">
                  <span className="ticket-copy">
                    <span className="ticket-title">{item.label}</span>
                    <span className="ticket-meta">{item.line}</span>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </section>
        <button
          className="pill ticket-create-submit account-sign-out"
          type="button"
          onClick={() => void signOut()}
        >
          Sign out
        </button>
      </main>
    );
  }

  return (
    <main className="page page-app">
      <h1 className="queue-title">{profile?.email ?? "Technician"}</h1>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      {!error ? (
        <>
          <section className="account-section" aria-labelledby="account-profile-title">
            <h2 id="account-profile-title" className="ticket-section">
              Profile
            </h2>
            {profile ? (
              <ProfileFacts email={profile.email} role={profile.role} />
            ) : (
              <p className="muted" role="status">
                Loading…
              </p>
            )}
          </section>
          <section className="account-section" aria-labelledby="account-overview-title">
            <h2 id="account-overview-title" className="ticket-section">
              Workload
            </h2>
            <p className="muted">Assigned tickets on this account, including paused.</p>
            {metrics ? (
              <MetricStrip cells={metrics} />
            ) : (
              <p className="muted" role="status">
                Loading…
              </p>
            )}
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
            {assignedError ? (
              <p className="error" role="alert">
                {assignedError}
              </p>
            ) : null}
            {assigned === null && !assignedError ? (
              <p className="muted" role="status">
                Loading…
              </p>
            ) : null}
            {assigned && assigned.length === 0 && !assignedError ? (
              <p className="section-empty muted">No assigned tickets.</p>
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

function ProfileFacts({ email, role }: { email: string; role: string }) {
  return (
    <dl className="account-facts">
      <div>
        <dt>Email</dt>
        <dd>{email}</dd>
      </div>
      <div>
        <dt>Role</dt>
        <dd>{formatRole(role)}</dd>
      </div>
    </dl>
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
    return <p className="section-empty muted">{empty}</p>;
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
