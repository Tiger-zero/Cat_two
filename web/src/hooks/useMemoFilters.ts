import { useMemo } from "react";
import { type MemoFilter, useMemoFilterContext } from "@/contexts/MemoFilterContext";
import { getLocalDayTimestampRange, parseCreatedRange } from "@/lib/calendar-utils";
import { combineCELFilters } from "@/lib/cel-filter";
import { buildMemoCreatorFilter } from "@/lib/resource-names";

const tagBranch = (path: string) => `${JSON.stringify(path)} in tags || tags.exists(t, t.startsWith(${JSON.stringify(path + "/")}))`;

export interface UseMemoFiltersOptions {
  creatorName?: string;
  includePinned?: boolean;
}

interface BuildMemoFilterOptions {
  creatorName?: string;
  filters: MemoFilter[];
  includePinned: boolean;
}

export const buildMemoFilter = ({ creatorName, filters, includePinned }: BuildMemoFilterOptions): string | undefined => {
  const conditions: string[] = [];
  const groups: Record<"includeAny" | "excludeAny", string[]> = { includeAny: [], excludeAny: [] };

  if (creatorName) {
    const creatorFilter = buildMemoCreatorFilter(creatorName);
    if (creatorFilter) {
      conditions.push(creatorFilter);
    }
  }

  for (const filter of filters) {
    if (filter.factor === "contentSearch") {
      conditions.push(`content.contains(${JSON.stringify(filter.value)})`);
    } else if (filter.factor === "celSearch") {
      conditions.push(filter.value);
    } else if (filter.factor === "tagSearch") {
      conditions.push(tagBranch(filter.value));
    } else if (filter.factor === "includeAny" || filter.factor === "excludeAny") {
      groups[filter.factor].push(tagBranch(filter.value));
    } else if (filter.factor === "untagged") {
      conditions.push("size(tags) == 0");
    } else if (filter.factor === "source" && (filter.value === "web" || filter.value === "unknown")) {
      conditions.push(`creation_channel == ${JSON.stringify(filter.value)}`);
    } else if (filter.factor === "pinned") {
      if (includePinned) {
        conditions.push(`pinned`);
      }
    } else if (filter.factor === "property.hasLink") {
      conditions.push(`has_link`);
    } else if (filter.factor === "property.hasTaskList") {
      conditions.push(`has_task_list`);
    } else if (filter.factor === "property.hasCode") {
      conditions.push(`has_code`);
    } else if (filter.factor === "property.hasAttachments") {
      conditions.push(`has_attachments`);
    } else if (filter.factor === "property.hasImage") {
      conditions.push(`has_image`);
    } else if (filter.factor === "displayTime" || filter.factor === "createdRange") {
      const range = filter.factor === "createdRange" ? parseCreatedRange(filter.value) : getLocalDayTimestampRange(filter.value);
      if (!range && filter.factor === "createdRange") return "(false)";
      if (range) {
        conditions.push(`created_ts >= timestamp(${range.startTimestamp}) && created_ts < timestamp(${range.endTimestamp})`);
      }
    }
  }

  // Legacy tagSearch terms stay independent. Negate the entire exclusion group.
  if (groups.includeAny.length) conditions.push(groups.includeAny.join(" || "));
  if (groups.excludeAny.length) conditions.push(`!(${groups.excludeAny.join(" || ")})`);
  return combineCELFilters(...conditions);
};

export const useMemoFilters = (options: UseMemoFiltersOptions = {}): string | undefined => {
  const { creatorName, includePinned = false } = options;

  const { filters } = useMemoFilterContext();

  return useMemo(() => buildMemoFilter({ creatorName, filters, includePinned }), [creatorName, filters, includePinned]);
};
