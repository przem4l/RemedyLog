import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { overviewMetrics, overviewWorkload, slaBreachCell } from "../analytics/overview";
import { TrendChart } from "../analytics/TrendChart";
import {
  analyticsRanges,
  parseAnalyticsRange,
  writeAnalyticsRange,
} from "../analytics/range";
import { useAuth } from "../auth/AuthProvider";
import { MetricStrip } from "../components/MetricStrip";
import type { AnalyticsOverview } from "../types/api";

export function AnalyticsPage() {
  const { client } = useAuth();
  const [searchParams, setSearchParams] = useSearchParams();
  const range = useMemo(
    () => parseAnalyticsRange(new URLSearchParams(searchParams.toString())),
    [searchParams],
  );
  const [overview, setOverview] = useState<AnalyticsOverview | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setOverview(null);
      try {
        const next = await client.analyticsOverview(range);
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
  }, [client, range]);

  const sla = overview ? slaBreachCell(overview.sla_breach_rate) : null;
  const workload = overview ? overviewWorkload(overview) : [];
  const created = overview?.created ?? [];
  const resolved = overview?.resolved ?? [];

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
      <section className="analytics-trend" aria-labelledby="analytics-trend-title">
        <div className="analytics-trend-head">
          <h2 id="analytics-trend-title" className="section-title">
            Ticket volume
          </h2>
          <div className="chip-row" aria-label="Range">
            {analyticsRanges.map((item) => (
              <button
                key={item.id}
                type="button"
                aria-pressed={range === item.id}
                className={range === item.id ? "chip active" : "chip"}
                onClick={() => setSearchParams(writeAnalyticsRange(item.id))}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>
        {overview && created.length > 0 ? (
          <>
            <TrendChart created={created} resolved={resolved} range={range} />
            <p className="muted analytics-trend-caption">
              Resolved counts tickets in Solved, Client Approved, or Closed by updated time, not a
              separate resolved_at column.
            </p>
          </>
        ) : null}
      </section>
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
