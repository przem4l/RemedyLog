import { useState, type CSSProperties } from "react";

import type { AnalyticsBucket } from "../types/api";
import {
  analyticsRangeLabel,
  barPercent,
  formatBucketLabel,
  seriesTotal,
  showBucketLabel,
  trendMax,
  type AnalyticsRange,
} from "./range";

export function TrendChart({
  created,
  resolved,
  range,
}: {
  created: AnalyticsBucket[];
  resolved: AnalyticsBucket[];
  range: AnalyticsRange;
}) {
  if (range === "all") {
    return (
      <div className="trend-totals">
        <div className="metric-cell">
          <p className="metric-label">Created</p>
          <p className="metric-value accent">{seriesTotal(created)}</p>
        </div>
        <div className="metric-cell">
          <p className="metric-label">Resolved</p>
          <p className="metric-value ok">{seriesTotal(resolved)}</p>
        </div>
      </div>
    );
  }

  const max = trendMax(created, resolved);
  const n = Math.max(created.length, resolved.length);
  const ticks = Array.from({ length: n }, (_, index) => {
    const iso = created[index]?.t ?? resolved[index]?.t ?? "";
    return showBucketLabel(index, n, range)
      ? { iso, index, label: formatBucketLabel(iso, range) }
      : null;
  }).filter((tick): tick is { iso: string; index: number; label: string } => tick !== null);

  return (
    <div
      className={`trend-chart${n > 16 ? " trend-chart-dense" : ""}`}
      style={{ ["--buckets"]: n } as CSSProperties}
    >
      <TrendRow
        label="Created"
        series={created}
        max={max}
        range={range}
        tone="created"
        ticks={ticks}
      />
      <TrendRow
        label="Resolved"
        series={resolved}
        max={max}
        range={range}
        tone="resolved"
        ticks={ticks}
      />
    </div>
  );
}

function TrendRow({
  label,
  series,
  max,
  range,
  tone,
  ticks,
}: {
  label: string;
  series: AnalyticsBucket[];
  max: number;
  range: AnalyticsRange;
  tone: "created" | "resolved";
  ticks: { iso: string; index: number; label: string }[];
}) {
  const [active, setActive] = useState<number | null>(null);
  const bucket = active !== null ? series[active] : null;
  const total = seriesTotal(series);

  return (
    <div className="trend-row">
      <p className="trend-row-label">
        <span>{label}</span>
        <span className="trend-hover-stat">
          <span className="trend-hover-label">
            {bucket ? formatBucketLabel(bucket.t, range) : analyticsRangeLabel(range)}
          </span>
          <span className={`trend-hover-value trend-hover-value-${tone}`}>
            {bucket ? bucket.count : total}
          </span>
        </span>
      </p>
      <div className="trend-plot-main">
        <div className="trend-bars" role="img" aria-label={label}>
          {series.map((item, index) => (
            <button
              key={`${item.t}-${index}`}
              type="button"
              className={`trend-bar trend-bar-${tone}${active === index ? " is-active" : ""}`}
              aria-label={`${formatBucketLabel(item.t, range)} · ${item.count}`}
              onPointerEnter={() => setActive(index)}
              onPointerLeave={() => setActive((current) => (current === index ? null : current))}
              onMouseEnter={() => setActive(index)}
              onMouseLeave={() => setActive((current) => (current === index ? null : current))}
              onFocus={() => setActive(index)}
              onBlur={() => setActive((current) => (current === index ? null : current))}
            >
              <span
                className="trend-bar-fill"
                style={{ height: `${barPercent(item.count, max)}%` }}
              />
            </button>
          ))}
        </div>
        <div className="trend-axis" aria-hidden="true">
          {ticks.map((tick) => (
            <span key={`${tick.iso}-${tick.index}`}>{tick.label}</span>
          ))}
        </div>
      </div>
    </div>
  );
}
