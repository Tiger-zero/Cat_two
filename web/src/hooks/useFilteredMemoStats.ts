import { useMemo } from "react";
import { useView } from "@/contexts/ViewContext";
import { useUserStats } from "@/hooks/useUserQueries";
import { mergeTagCounts } from "@/lib/tag";
import type { StatisticsData } from "@/types/statistics";

export interface FilteredMemoStats {
  statistics: StatisticsData;
  tags: Record<string, number>;
  loading: boolean;
  summary?: CollectionSummary;
}

export interface CollectionSummary {
  memoCount: number;
  tagCount: number;
  recordedDays: number;
}

export function useFilteredMemoStats({ userName, enabled }: { userName?: string; enabled: boolean }): FilteredMemoStats {
  const { timeBasis } = useView();
  const { data, isLoading } = useUserStats(userName, { enabled });
  return useMemo(() => {
    const created = data?.dailyActivity?.createdCounts ?? {};
    const tags = mergeTagCounts(data?.tagCounts);
    return {
      statistics: { timeBasis, activityStats: timeBasis === "update_time" ? (data?.dailyActivity?.updatedCounts ?? {}) : created },
      tags,
      loading: isLoading,
      summary: data && { memoCount: data.totalMemoCount, tagCount: Object.keys(tags).length, recordedDays: Object.keys(created).length },
    };
  }, [data, timeBasis, isLoading]);
}
