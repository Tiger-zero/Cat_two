export interface StatisticsViewProps {
  className?: string;
}

export interface StatisticsData {
  /** Note counts by creation date in Asia/Shanghai, independent of the list order. */
  activityStats: Record<string, number>;
}
