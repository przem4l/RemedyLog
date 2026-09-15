import { useEffect, useState } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { overviewMetrics, overviewWorkload, slaBreachCell } from "../analytics/overview";
import { useAuth } from "../auth/AuthProvider";
import { MetricStrip } from "../components/MetricStrip";
import type { AnalyticsOverview } from "../types/api";

export function AnalyticsPage() {
  const { client } = useAuth();
  const [overview, setOverview] = useState<AnalyticsOverview | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setOverview(null);
      try {
        const next = await client.analyticsOverview();
        if (!cancelled) {
          setOverview(next);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load analytics.");
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  const sla = overview ? slaBreachCell(overview.sla_breach_rate) : null;
  const workload = overview ? overviewWorkload(overview) : [];

  return (
    <main className="page page-app">
      <h1 className="brand">Analytics</h1>
      {error ? <p className="error">{error}</p> : null}
      {overview ? <MetricStrip cells={overviewMetrics(overview)} /> : null}
      {sla ? (
        <div className="sla-hero">
          <p className="metric-label">{sla.label}</p>
          <p className={`metric-value${sla.tone && sla.tone !== "default" ? ` ${sla.tone}` : ""}`}>
            {sla.value}
          </p>
        </div>
      ) : null}
      {!overview && !error ? <p className="muted">Loading…</p> : null}
      {overview ? (
        <section className="handover-section">
          <p className="muted">Workload</p>
          {workload.length === 0 ? (
            <p className="muted">No technicians with active tickets.</p>
          ) : (
            <ul className="ticket-list">
              {workload.map((row) => (
                <li key={row.id}>
                  <Link to={`/account/${row.id}`} className="ticket-row">
                    <span className="ticket-copy">
                      <span className="ticket-title">{row.email}</span>
                      <span className="ticket-meta">{row.active_tickets} active</span>
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>
      ) : null}
    </main>
  );
}
