import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";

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
            <p className="muted">Live tickets. Charts below follow the selected range.</p>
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
            workload={workload}
            workloadLinks={Object.fromEntries(
              workload.map((row) => [
                row.id,
                `/account/${row.id}${searchParams.toString() ? `?${searchParams}` : ""}`,
              ]),
            )}
          />
        </>
      ) : null}
    </main>
  );
}
