import { useEffect, useState } from "react";
import { useParams } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { MetricStrip } from "../components/MetricStrip";
import { canViewTechnician } from "../me/access";
import { profileMetrics } from "../me/metrics";
import { can, formatRole } from "../rbac";
import type { RoleLimit, TechnicianStats, User } from "../types/api";

export function MePage() {
  const { id } = useParams();
  const { user, client, signOut } = useAuth();
  const targetId = id ?? user?.id;
  const self = Boolean(user && targetId === user.id);
  const [stats, setStats] = useState<TechnicianStats | null>(null);
  const [limits, setLimits] = useState<RoleLimit[] | null>(null);
  const [profile, setProfile] = useState<User | null>(null);
  const [error, setError] = useState("");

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
          <button
            className="pill"
            type="button"
            style={{ marginTop: "2rem" }}
            onClick={() => void signOut()}
          >
            Sign out
          </button>
        </>
      ) : profile ? (
        <p className="meta">{formatRole(profile.role)}</p>
      ) : null}
    </main>
  );
}
