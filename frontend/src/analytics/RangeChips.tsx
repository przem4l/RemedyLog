import {
  analyticsRanges,
  analyticsToday,
  isAnalyticsPreset,
  splitCalendarPeriod,
  writeCalendarPeriod,
  type AnalyticsRange,
} from "./range";

export function RangeControls({
  range,
  onChange,
}: {
  range: AnalyticsRange;
  onChange: (next: AnalyticsRange) => void;
}) {
  const today = analyticsToday();
  const period = isAnalyticsPreset(range) ? null : splitCalendarPeriod(range);
  const from = period?.from ?? "";
  const to = period?.to ?? "";
  const day = period && period.from === period.to ? period.from : "";

  return (
    <div className="analytics-range">
      <div className="chip-row" aria-label="Range">
        {analyticsRanges.map((item) => (
          <button
            key={item.id}
            type="button"
            aria-pressed={range === item.id}
            className={range === item.id ? "chip active" : "chip"}
            onClick={() => onChange(item.id)}
          >
            {item.label}
          </button>
        ))}
      </div>
      <div className="range-dates">
        <label className="range-date">
          <span>Day</span>
          <input
            type="date"
            max={today}
            value={day}
            onChange={(event) => {
              const value = event.target.value;
              if (value) {
                onChange(value);
              }
            }}
          />
        </label>
        <label className="range-date">
          <span>From</span>
          <input
            type="date"
            max={today}
            value={from}
            onChange={(event) => {
              const value = event.target.value;
              if (value) {
                onChange(writeCalendarPeriod(value, to || value));
              }
            }}
          />
        </label>
        <label className="range-date">
          <span>To</span>
          <input
            type="date"
            max={today}
            value={to}
            onChange={(event) => {
              const value = event.target.value;
              if (value) {
                onChange(writeCalendarPeriod(from || value, value));
              }
            }}
          />
        </label>
      </div>
    </div>
  );
}
