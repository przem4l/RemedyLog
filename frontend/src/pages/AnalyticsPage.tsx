import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { AnalyticsCharts, ChartCard } from "../analytics/AnalyticsCharts";
import { CapacityTable } from "../analytics/CapacityTable";
import { InboxCard } from "../analytics/InboxCard";
import { overviewInbox, overviewMetrics, overviewSla } from "../analytics/overview";
import { parseAnalyticsRange, writeAnalyticsRange } from "../analytics/range";
import { useAuth } from "../auth/AuthProvider";
import { InfoTip } from "../components/InfoTip";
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

  const sla = overview ? overviewSla(overview) : [];
  const inbox = overview ? overviewInbox(overview) : null;
  const created = overview?.created ?? [];
  const resolved = overview?.resolved ?? [];
  const bottlenecks = overview?.bottlenecks ?? [];

  function setRange(next: typeof range) {
    setSearchParams(writeAnalyticsRange(next));
  }

  return (
    <main className="page page-app">
      <h1 className="queue-title">Analytics</h1>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      {!overview && !error ? (
        <p className="muted" role="status">
          Loading…
        </p>
      ) : null}
      {overview && inbox ? (
        <>
          <section className="analytics-section" aria-labelledby="analytics-overview-title">
            <div className="chart-panel-head">
              <h2 id="analytics-overview-title" className="ticket-section">
                Overview
              </h2>
              <InfoTip label="Live snapshot. Range chips apply to Categories and Volume only." />
            </div>
            <div className="analytics-metrics">
              <MetricStrip cells={overviewMetrics(overview)} />
            </div>
          </section>
          <div className="analytics-grid">
            <ChartCard
              id="analytics-capacity-title"
              title="Capacity"
              caption="Live assigned tickets versus the role cap. Uncapped roles (999) show — and no bar. Breached is a live deadline; paused tickets are excluded from that count."
            >
              <CapacityTable
                rows={sla}
                links={Object.fromEntries(
                  sla.map((row) => [
                    row.id,
                    `/account/${row.id}${searchParams.toString() ? `?${searchParams}` : ""}`,
                  ]),
                )}
              />
            </ChartCard>
            <ChartCard
              id="analytics-inbox-title"
              title="Inbox"
              caption="Open and unassigned. Oldest five. Same set as Queue → Inbox."
            >
              <InboxCard inbox={inbox} />
            </ChartCard>
          </div>
          <AnalyticsCharts
            range={range}
            onRangeChange={setRange}
            created={created}
            resolved={resolved}
            bottlenecks={bottlenecks}
          />
        </>
      ) : null}
    </main>
  );
}
