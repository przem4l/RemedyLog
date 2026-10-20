import { useState } from "react";

import { alignedBuckets } from "./series";
import { formatBucketLabel, showBucketLabel, trendMax, type AnalyticsRange } from "./range";
import type { AnalyticsBucket } from "../types/api";

const width = 640;
const height = 220;
const pad = { l: 36, r: 12, t: 16, b: 28 };

export function LineChart({
  created,
  resolved,
  range,
}: {
  created: AnalyticsBucket[];
  resolved: AnalyticsBucket[];
  range: AnalyticsRange;
}) {
  const buckets = alignedBuckets(created, resolved);
  const [hover, setHover] = useState<number | null>(null);
  const [locked, setLocked] = useState<number | null>(null);
  const active = hover ?? locked;

  if (buckets.length === 0) {
    return <p className="muted">No volume in this range.</p>;
  }

  const max = Math.max(1, trendMax(created, resolved));
  const innerW = width - pad.l - pad.r;
  const innerH = height - pad.t - pad.b;
  const xAt = (index: number) =>
    pad.l + (buckets.length === 1 ? innerW / 2 : (index / (buckets.length - 1)) * innerW);
  const yAt = (value: number) => pad.t + innerH - (value / max) * innerH;
  const line = (key: "created" | "resolved") =>
    buckets
      .map((bucket, index) => `${index === 0 ? "M" : "L"} ${xAt(index)} ${yAt(bucket[key])}`)
      .join(" ");
  const ticks = [max, Math.round(max / 2), 0];
  const picked = active !== null ? buckets[active] : null;

  function nearest(event: { clientX: number; clientY: number; currentTarget: SVGSVGElement }) {
    const svg = event.currentTarget;
    const matrix = svg.getScreenCTM();
    if (!matrix) {
      return 0;
    }
    const point = svg.createSVGPoint();
    point.x = event.clientX;
    point.y = event.clientY;
    const local = point.matrixTransform(matrix.inverse());
    let best = 0;
    let distance = Number.POSITIVE_INFINITY;
    buckets.forEach((_, index) => {
      const gap = Math.abs(xAt(index) - local.x);
      if (gap < distance) {
        distance = gap;
        best = index;
      }
    });
    return best;
  }

  return (
    <div className="line-chart">
      <p className="chart-readout">
        {picked
          ? `${formatBucketLabel(picked.t, range) || "Bucket"} · Created ${picked.created} · Resolved ${picked.resolved}`
          : "Select a point to read that bucket."}
      </p>
      <svg
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={`Created and resolved, ${buckets.length} buckets`}
        onPointerMove={(event) => setHover(nearest(event))}
        onPointerLeave={() => setHover(null)}
        onClick={(event) => {
          const index = nearest(event);
          setLocked((current) => (current === index ? null : index));
        }}
      >
        {ticks.map((tick) => (
          <g key={tick}>
            <line
              x1={pad.l}
              x2={width - pad.r}
              y1={yAt(tick)}
              y2={yAt(tick)}
              className="chart-grid"
            />
            <text x={pad.l - 8} y={yAt(tick) + 4} className="chart-axis" textAnchor="end">
              {tick}
            </text>
          </g>
        ))}
        <path d={line("created")} className="chart-line chart-line-created" />
        <path d={line("resolved")} className="chart-line chart-line-resolved" />
        {buckets.map((bucket, index) => (
          <g key={`${bucket.t}-${index}`}>
            <circle
              cx={xAt(index)}
              cy={yAt(bucket.created)}
              r={active === index ? 4.5 : 2.5}
              className="chart-dot chart-dot-created"
            />
            <circle
              cx={xAt(index)}
              cy={yAt(bucket.resolved)}
              r={active === index ? 4.5 : 2.5}
              className="chart-dot chart-dot-resolved"
            />
            {showBucketLabel(index, buckets.length) ? (
              <text x={xAt(index)} y={height - 8} className="chart-axis" textAnchor="middle">
                {formatBucketLabel(bucket.t, range)}
              </text>
            ) : null}
          </g>
        ))}
      </svg>
    </div>
  );
}
