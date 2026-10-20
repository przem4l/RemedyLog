import { useState, type ReactNode } from "react";

import { BarList } from "./BarList";
import { ColumnChart } from "./ColumnChart";
import { LineChart } from "./LineChart";
import { RangeControls } from "./RangeChips";
import { formatBucketLabel, analyticsRangeLabel, seriesTotal, type AnalyticsRange } from "./range";
import { alignedBuckets, categoryCounts, netCounts, subcategoryCounts } from "./series";
import type { AnalyticsBucket, BottleneckRow, WorkloadRow } from "../types/api";

export function AnalyticsCharts({
  range,
  onRangeChange,
  created,
  resolved,
  bottlenecks,
  workload,
  workloadLinks,
  volumeCaption = "Resolved counts tickets in Solved, Client Approved, or Closed by updated time.",
  categoryCaption = "Created tickets in the selected range, trash excluded.",
  headingPrefix = "analytics",
}: {
  range: AnalyticsRange;
  onRangeChange: (range: AnalyticsRange) => void;
  created: AnalyticsBucket[];
  resolved: AnalyticsBucket[];
  bottlenecks: BottleneckRow[];
  workload?: WorkloadRow[];
  workloadLinks?: Record<string, string>;
  volumeCaption?: string;
  categoryCaption?: string;
  headingPrefix?: string;
}) {
  const [volumeKind, setVolumeKind] = useState<"line" | "bars">("line");
  const buckets = alignedBuckets(created, resolved);
  const labels = buckets.map((bucket) => formatBucketLabel(bucket.t, range));
  const categories = categoryCounts(bottlenecks);
  const subcategories = subcategoryCounts(bottlenecks);
  const net = netCounts(created, resolved, range);

  return (
    <>
      <div className="analytics-toolbar" id={`${headingPrefix}-range`}>
        <RangeControls range={range} onChange={onRangeChange} />
      </div>
      <section className="analytics-section" aria-labelledby={`${headingPrefix}-volume-title`}>
        <div className="ticket-panel chart-panel">
          <div className="chart-panel-head">
            <h2 id={`${headingPrefix}-volume-title`} className="ticket-section">
              Volume
            </h2>
            <div className="chip-row chart-kind" aria-label="Volume chart">
              <button
                type="button"
                aria-pressed={volumeKind === "line"}
                className={volumeKind === "line" ? "chip active" : "chip"}
                onClick={() => setVolumeKind("line")}
              >
                Line
              </button>
              <button
                type="button"
                aria-pressed={volumeKind === "bars"}
                className={volumeKind === "bars" ? "chip active" : "chip"}
                onClick={() => setVolumeKind("bars")}
              >
                Bars
              </button>
            </div>
          </div>
          <p className="muted">
            Created {seriesTotal(created)} · Resolved {seriesTotal(resolved)} ·{" "}
            {analyticsRangeLabel(range)}
          </p>
          <ChartLegend />
          {volumeKind === "line" ? (
            <LineChart created={created} resolved={resolved} range={range} />
          ) : (
            <ColumnChart
              labels={labels}
              series={[
                {
                  id: "created",
                  label: "Created",
                  tone: "created",
                  values: buckets.map((bucket) => bucket.created),
                },
                {
                  id: "resolved",
                  label: "Resolved",
                  tone: "resolved",
                  values: buckets.map((bucket) => bucket.resolved),
                },
              ]}
            />
          )}
          <p className="muted analytics-trend-caption">{volumeCaption}</p>
        </div>
      </section>
      <div className="analytics-grid">
        <ChartCard
          id={`${headingPrefix}-categories-title`}
          title="Categories"
          caption={categoryCaption}
        >
          <BarList rows={categories} empty="No tickets in this range." />
        </ChartCard>
        <ChartCard
          id={`${headingPrefix}-subcategories-title`}
          title="Subcategories"
          caption="Top subcategories created in the selected range."
        >
          <BarList rows={subcategories} empty="No tickets in this range." />
        </ChartCard>
        <ChartCard
          id={`${headingPrefix}-net-title`}
          title="Net"
          caption="Created minus resolved in each bucket."
        >
          <ColumnChart
            labels={net.map((row) => row.label)}
            series={[{ id: "net", label: "Net", tone: "net", values: net.map((row) => row.value) }]}
          />
        </ChartCard>
        {workload ? (
          <ChartCard
            id={`${headingPrefix}-workload-title`}
            title="Workload"
            caption="Active assigned tickets, including paused."
          >
            <BarList
              rows={workload.map((row) => ({
                key: row.id,
                label: row.email,
                value: row.active_tickets,
              }))}
              links={workloadLinks}
              empty="No technicians."
            />
          </ChartCard>
        ) : null}
      </div>
    </>
  );
}

function ChartLegend() {
  return (
    <ul className="chart-legend">
      <li>
        <span className="chart-swatch chart-swatch-created" />
        Created
      </li>
      <li>
        <span className="chart-swatch chart-swatch-resolved" />
        Resolved
      </li>
    </ul>
  );
}

function ChartCard({
  id,
  title,
  caption,
  children,
}: {
  id: string;
  title: string;
  caption: string;
  children: ReactNode;
}) {
  return (
    <section className="analytics-section" aria-labelledby={id}>
      <div className="ticket-panel chart-panel">
        <div className="chart-panel-head">
          <h2 id={id} className="ticket-section">
            {title}
          </h2>
        </div>
        {children}
        <p className="muted analytics-trend-caption">{caption}</p>
      </div>
    </section>
  );
}
