import type { ReactNode } from "react";

import { BarList } from "./BarList";
import { ColumnChart } from "./ColumnChart";
import { RangeControls } from "./RangeChips";
import { SlaTable } from "./SlaTable";
import { formatBucketLabel, analyticsRangeLabel, seriesTotal, type AnalyticsRange } from "./range";
import { alignedBuckets, categoryCounts } from "./series";
import type { AnalyticsBucket, BottleneckRow, SlaAssigneeRow } from "../types/api";

export function AnalyticsCharts({
  range,
  onRangeChange,
  created,
  resolved,
  bottlenecks,
  sla,
  slaLinks,
  volumeCaption = "Resolved counts tickets in Solved, Client Approved, or Closed by updated time.",
  categoryCaption = "Created tickets in the selected range, trash excluded.",
  headingPrefix = "analytics",
}: {
  range: AnalyticsRange;
  onRangeChange: (range: AnalyticsRange) => void;
  created: AnalyticsBucket[];
  resolved: AnalyticsBucket[];
  bottlenecks: BottleneckRow[];
  sla?: SlaAssigneeRow[];
  slaLinks?: Record<string, string>;
  volumeCaption?: string;
  categoryCaption?: string;
  headingPrefix?: string;
}) {
  const buckets = alignedBuckets(created, resolved);
  const labels = buckets.map((bucket) => formatBucketLabel(bucket.t, range));
  const categories = categoryCounts(bottlenecks);

  return (
    <>
      <div className="analytics-toolbar" id={`${headingPrefix}-range`}>
        <RangeControls range={range} onChange={onRangeChange} />
      </div>
      {sla ? (
        <div className="analytics-grid">
          <ChartCard
            id={`${headingPrefix}-sla-title`}
            title="SLAs"
            caption="Active assigned tickets. At risk is a live deadline within 8 hours. Paused is excluded from breach and at risk."
          >
            <SlaTable rows={sla} links={slaLinks} />
          </ChartCard>
          <ChartCard
            id={`${headingPrefix}-categories-title`}
            title="Categories"
            caption={categoryCaption}
          >
            <BarList rows={categories} empty="No tickets in this range." />
          </ChartCard>
        </div>
      ) : (
        <div className="analytics-grid">
          <ChartCard
            id={`${headingPrefix}-categories-title`}
            title="Categories"
            caption={categoryCaption}
          >
            <BarList rows={categories} empty="No tickets in this range." />
          </ChartCard>
        </div>
      )}
      <section className="analytics-section" aria-labelledby={`${headingPrefix}-volume-title`}>
        <div className="ticket-panel chart-panel">
          <div className="chart-panel-head">
            <h2 id={`${headingPrefix}-volume-title`} className="ticket-section">
              Volume
            </h2>
          </div>
          <p className="muted">
            Created {seriesTotal(created)} · Resolved {seriesTotal(resolved)} ·{" "}
            {analyticsRangeLabel(range)}
          </p>
          <ChartLegend />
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
          <p className="muted analytics-trend-caption">{volumeCaption}</p>
        </div>
      </section>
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
