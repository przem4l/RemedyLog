import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { AnalyticsCharts } from "../analytics/AnalyticsCharts";
import { overviewMetrics, overviewWorkload } from "../analytics/overview";
import { parseAnalyticsRange, writeAnalyticsRange } from "../analytics/range";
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

  const workload = overview ? overviewWorkload(overview) : [];
  const created = overview?.created ?? [];
  const resolved = overview?.resolved ?? [];
  const bottlenecks = overview?.bottlenecks ?? [];

  function setRange(next: typeof range) {
    setSearchParams(writeAnalyticsRange(next));
  }

  return (
    <main className="page page-app">
      <h1 className="queue-title">Analytics</h1>
      {error ? <p className="error">{error}</p> : null}
      {!overview && !error ? <p className="muted">Loading…</p> : null}
      {overview ? (
        <>
          <section className="analytics-section" aria-labelledby="analytics-overview-title">
            <h2 id="analytics-overview-title" className="ticket-section">
              Overview
            </h2>
            <div className="analytics-metrics">
              <MetricStrip cells={overviewMetrics(overview)} />
            </div>
          </section>
          <AnalyticsCharts
            range={range}
            onRangeChange={setRange}
            created={created}
            resolved={resolved}
            bottlenecks={bottlenecks}
          />
          <section className="analytics-section" aria-labelledby="analytics-workload-title">
            <h2 id="analytics-workload-title" className="ticket-section">
              Workload
            </h2>
            {workload.length === 0 ? (
              <p className="queue-empty muted">No technicians with active tickets.</p>
            ) : (
              <ul className="ticket-list">
                {workload.map((row) => (
                  <li key={row.id}>
                    <Link
                      to={`/account/${row.id}${searchParams.toString() ? `?${searchParams}` : ""}`}
                      className="ticket-row"
                    >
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
        </>
      ) : null}
    </main>
  );
}
