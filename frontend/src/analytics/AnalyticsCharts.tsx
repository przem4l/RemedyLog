import { CategoryBars } from "./CategoryBars";
import { RangeControls } from "./RangeChips";
import { TrendChart } from "./TrendChart";
import { analyticsRangeLabel, type AnalyticsRange } from "./range";
import type { AnalyticsBucket, BottleneckRow } from "../types/api";

export function AnalyticsCharts({
  range,
  onRangeChange,
  created,
  resolved,
  bottlenecks,
  volumeCaption = "Resolved counts tickets in Solved, Client Approved, or Closed by updated time, not a separate resolved_at column.",
  categoryCaption = "Created tickets in the selected range, trash excluded.",
  headingPrefix = "analytics",
}: {
  range: AnalyticsRange;
  onRangeChange: (range: AnalyticsRange) => void;
  created: AnalyticsBucket[];
  resolved: AnalyticsBucket[];
  bottlenecks: BottleneckRow[];
  volumeCaption?: string;
  categoryCaption?: string;
  headingPrefix?: string;
}) {
  const rows = bottlenecks;
  const categoryTotal = rows.reduce((sum, row) => sum + row.ticket_count, 0);
  const volumeId = `${headingPrefix}-trend-title`;
  const categoriesId = `${headingPrefix}-categories-title`;
  const rangeId = `${headingPrefix}-range`;

  return (
    <>
      <section className="analytics-section analytics-trend" aria-labelledby={volumeId}>
        <div className="analytics-trend-head">
          <h2 id={volumeId} className="section-title">
            Ticket volume
          </h2>
          <div id={rangeId}>
            <RangeControls range={range} onChange={onRangeChange} />
          </div>
        </div>
        {created.length > 0 ? (
          <>
            <TrendChart created={created} resolved={resolved} range={range} />
            <p className="muted analytics-trend-caption">{volumeCaption}</p>
          </>
        ) : null}
      </section>
      <section className="analytics-section" aria-labelledby={categoriesId}>
        <div className="analytics-trend-head">
          <h2 id={categoriesId} className="section-title analytics-section-title">
            <span>Categories</span>
            <span className="trend-hover-stat">
              <span className="trend-hover-label">{analyticsRangeLabel(range)}</span>
              <span className="trend-hover-value trend-hover-value-created">{categoryTotal}</span>
            </span>
          </h2>
        </div>
        <CategoryBars rows={rows} />
        <p className="muted analytics-trend-caption">{categoryCaption}</p>
      </section>
    </>
  );
}
