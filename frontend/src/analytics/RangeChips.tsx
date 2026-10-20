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
  const custom = !isAnalyticsPreset(range);
  const period = custom ? splitCalendarPeriod(range) : null;
  const from = period?.from ?? today;
  const to = period?.to ?? today;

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
        <button
          type="button"
          aria-pressed={custom}
          className={custom ? "chip active" : "chip"}
          onClick={() => {
            if (!custom) {
              onChange(writeCalendarPeriod(today, today));
            }
          }}
        >
          Custom
        </button>
      </div>
      {custom ? (
        <div className="range-dates">
          <label className="range-date">
            <span>From</span>
            <input
              type="date"
              aria-label="From"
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
              aria-label="To"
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
      ) : null}
    </div>
  );
}
