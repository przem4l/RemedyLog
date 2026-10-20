import { useState } from "react";

import { showBucketLabel } from "./range";

export type ColumnSeries = {
  id: string;
  label: string;
  tone: "created" | "resolved" | "net";
  values: number[];
};

export function ColumnChart({ labels, series }: { labels: string[]; series: ColumnSeries[] }) {
  const [active, setActive] = useState<number | null>(null);
  const n = labels.length;
  if (n === 0 || series.length === 0) {
    return <p className="muted">No volume in this range.</p>;
  }

  const values = series.flatMap((item) => item.values);
  const min = Math.min(0, ...values);
  const max = Math.max(0, ...values);
  const span = max - min || 1;
  const picked = active !== null ? active : null;

  function heightOf(value: number) {
    return `${(Math.abs(value) / span) * 100}%`;
  }

  function offsetOf(value: number) {
    if (value >= 0) {
      return `${((max - value) / span) * 100}%`;
    }
    return `${((max - 0) / span) * 100}%`;
  }

  return (
    <div className="column-chart">
      <p className="chart-readout">
        {picked !== null
          ? `${labels[picked]} · ${series.map((item) => `${item.label} ${item.values[picked] ?? 0}`).join(" · ")}`
          : "Select a bar to read that bucket."}
      </p>
      <div className="column-plot" style={{ ["--cols" as string]: n }}>
        {labels.map((label, index) => (
          <button
            key={`${label}-${index}`}
            type="button"
            className={`column-group${active === index ? " is-active" : ""}`}
            aria-label={`${label} · ${series.map((item) => `${item.label} ${item.values[index] ?? 0}`).join(", ")}`}
            onClick={() => setActive((current) => (current === index ? null : index))}
            onFocus={() => setActive(index)}
            onBlur={() => setActive((current) => (current === index ? null : current))}
          >
            <span className="column-slot">
              {series.map((item) => (
                <span key={item.id} className="column-track">
                  <span
                    className={`column-bar column-bar-${item.tone}${(item.values[index] ?? 0) < 0 ? " is-negative" : ""}`}
                    style={{
                      height: heightOf(item.values[index] ?? 0),
                      top: offsetOf(item.values[index] ?? 0),
                    }}
                  />
                </span>
              ))}
            </span>
            <span className="column-label">{showBucketLabel(index, n) ? label : ""}</span>
          </button>
        ))}
      </div>
    </div>
  );
}
