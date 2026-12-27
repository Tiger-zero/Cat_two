import { describe, expect, it } from "vitest";
import { getTooltipText } from "@/components/ActivityCalendar/utils";

// Minimal stub for the i18n translate fn — returns a deterministic string we can assert on.
const t = ((key: string, vars?: Record<string, unknown>) => {
  if (!vars) return key;
  const parts = Object.entries(vars).map(([k, v]) => `${k}=${String(v)}`);
  return `${key}|${parts.join(",")}`;
}) as Parameters<typeof getTooltipText>[2];

describe("getTooltipText", () => {
  it("includes the weekday and count even when the date is empty", () => {
    const text = getTooltipText(0, "2026-05-02", t);
    expect(text).toContain("2026-05-02 common.days.sat");
    expect(text).toContain("count=0");
  });

  it("labels the number of notes created that day", () => {
    const out = getTooltipText(3, "2026-05-02", t);
    expect(out).toContain("memo.count-memos-in-date");
    expect(out).toContain("count=3");
  });
});
