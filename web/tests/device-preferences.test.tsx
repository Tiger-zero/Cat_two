import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { DEVICE_PREFERENCES_KEY, updateDevicePreferences, useDevicePreferences } from "@/hooks/useDevicePreferences";

describe("device preferences", () => {
  beforeEach(() => localStorage.clear());

  it("enables the device features by default", () => {
    const { result } = renderHook(() => useDevicePreferences());
    expect(result.current).toEqual({ fontSize: 16, linkPreview: true, doubleClickEdit: true, memoHistory: true, relatedMemos: true });
  });

  it.each([undefined, "18", 12, 16.5, 21])("preserves other preferences when the saved font size is %s", (fontSize) => {
    localStorage.setItem(DEVICE_PREFERENCES_KEY, JSON.stringify({ fontSize, linkPreview: false, doubleClickEdit: "yes" }));
    const { result } = renderHook(() => useDevicePreferences());
    expect(result.current).toEqual({ fontSize: 16, linkPreview: false, doubleClickEdit: true, memoHistory: true, relatedMemos: true });
  });

  it("persists updates and shares them with every reader", () => {
    const first = renderHook(() => useDevicePreferences());
    const second = renderHook(() => useDevicePreferences());
    act(() => updateDevicePreferences({ fontSize: 18 }));
    act(() => updateDevicePreferences({ doubleClickEdit: false }));
    const expected = { fontSize: 18, linkPreview: true, doubleClickEdit: false, memoHistory: true, relatedMemos: true };
    expect(first.result.current).toEqual(expected);
    expect(second.result.current).toEqual(expected);
    expect(JSON.parse(localStorage.getItem(DEVICE_PREFERENCES_KEY) ?? "null")).toEqual(expected);
  });
});
