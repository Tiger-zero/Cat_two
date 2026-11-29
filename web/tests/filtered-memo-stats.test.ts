import { renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { useFilteredMemoStats } from "@/hooks/useFilteredMemoStats";
import { useUserStats } from "@/hooks/useUserQueries";

vi.mock("@/contexts/ViewContext", () => ({ useView: () => ({ timeBasis: "create_time" }) }));
vi.mock("@/hooks/useUserQueries", () => ({ useUserStats: vi.fn(() => ({ isLoading: false })) }));

it("defers sidebar statistics until enabled, with no grouped fallback for a missing account", () => {
  const { result, rerender } = renderHook(
    ({ userName, enabled }: { userName?: string; enabled: boolean }) => useFilteredMemoStats({ userName, enabled }),
    { initialProps: { userName: undefined, enabled: false } as { userName?: string; enabled: boolean } },
  );
  expect(useUserStats).toHaveBeenLastCalledWith(undefined, { enabled: false });
  expect(result.current.summary).toBeUndefined();
  rerender({ userName: "users/owner", enabled: true });
  expect(useUserStats).toHaveBeenLastCalledWith("users/owner", { enabled: true });
});
