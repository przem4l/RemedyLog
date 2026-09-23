import { describe, expect, it } from "vitest";

import {
  analyticsRangeLabel,
  barPercent,
  formatBucketLabel,
  parseAnalyticsRange,
  seriesTotal,
  showBucketLabel,
  trendMax,
  writeAnalyticsRange,
} from "../src/analytics/range";

describe("analytics range URL", () => {
  it("defaults to 14d and omits it when writing", () => {
    expect(parseAnalyticsRange(new URLSearchParams())).toBe("14d");
    expect(parseAnalyticsRange(new URLSearchParams("range=nope"))).toBe("14d");
    expect(writeAnalyticsRange("14d").toString()).toBe("");
    expect(writeAnalyticsRange("30d").toString()).toBe("range=30d");
    expect(parseAnalyticsRange(new URLSearchParams("range=2026-09-17"))).toBe("2026-09-17");
    expect(parseAnalyticsRange(new URLSearchParams("range=2026-09-01:2026-09-17"))).toBe(
      "2026-09-01:2026-09-17",
    );
    expect(writeAnalyticsRange("2026-09-17").toString()).toBe("range=2026-09-17");
  });
});

describe("trend bars", () => {
  it("keeps a zero-count bar at 0% so CSS min-height still shows a stub", () => {
    expect(
      trendMax(
        [
          { t: "a", count: 3 },
          { t: "b", count: 0 },
        ],
        [{ t: "a", count: 1 }],
      ),
    ).toBe(3);
    expect(barPercent(0, 3)).toBe(0);
    expect(barPercent(1, 3)).toBeGreaterThan(0);
    expect(barPercent(3, 3)).toBe(100);
  });

  it("labels hours, days, and months", () => {
    expect(formatBucketLabel("2026-09-20T12:00:00+02:00", "1d")).toBe("12:00");
    expect(formatBucketLabel("2026-09-20T00:00:00+02:00", "14d")).toBe("20 Sep");
    expect(formatBucketLabel("2026-09-01T00:00:00+02:00", "1y")).toBe("Sep 2026");
    expect(formatBucketLabel("2026-09-01T00:00:00+02:00", "all")).toBe("Sep 2026");
    expect(formatBucketLabel("2026-09-17T12:00:00+02:00", "2026-09-17")).toBe("12:00");
    expect(formatBucketLabel("2026-09-02T00:00:00+02:00", "2026-09-01:2026-09-07")).toBe("2 Sep");
    expect(showBucketLabel(6, 14, "14d")).toBe(true);
    expect(showBucketLabel(1, 14, "14d")).toBe(false);
  });

  it("sums a series for the idle counter", () => {
    expect(
      seriesTotal([
        { t: "a", count: 3 },
        { t: "b", count: 1 },
      ]),
    ).toBe(4);
    expect(analyticsRangeLabel("7d")).toBe("7 days");
    expect(analyticsRangeLabel("14d")).toBe("14 days");
    expect(analyticsRangeLabel("2026-09-17")).toBe("17 Sep");
    expect(analyticsRangeLabel("2026-09-01:2026-09-07")).toBe("1 Sep – 7 Sep");
  });
});
