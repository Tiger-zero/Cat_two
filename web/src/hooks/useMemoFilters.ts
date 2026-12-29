import { create } from "@bufbuild/protobuf";
import { useMemo } from "react";
import { getMemoDateRange, isDateFilter, type MemoFilter, useMemoFilterContext } from "@/contexts/MemoFilterContext";
import { combineCELFilters } from "@/lib/cel-filter";
import { type ListMemosRequest, MemoSearchSchema } from "@/types/proto/api/memo_service_pb";

type MemoConditions = Partial<Pick<ListMemosRequest, "filter" | "search">>;

// Keep advanced expressions intact. Literal values never become CEL in the browser.
export const buildMemoFilter = (filters: MemoFilter[]): MemoConditions => {
  const expressions: string[] = [];
  const search = create(MemoSearchSchema);
  let structured = false;
  for (const item of filters) {
    const { factor, value } = item;
    if (factor === "celSearch") {
      expressions.push(value);
      continue;
    }
    if (factor === "contentSearch") search.keywords.push(value);
    else if (factor === "tagSearch") search.allTags.push(value);
    else if (factor === "includeAny" || factor === "excludeAny") search[factor].push(value);
    else if (factor === "untagged") search.hasTags = false;
    else if (factor === "source" && (value === "web" || value === "unknown")) {
      if (search.creationChannel && search.creationChannel !== value) return { filter: "(false)" };
      search.creationChannel = value;
    } else if (factor === "pinned") search.pinned = true;
    else if (factor === "property.hasLink") search.hasLink = true;
    else if (factor === "property.hasTaskList") search.hasTaskList = true;
    else if (factor === "property.hasCode") search.hasCode = true;
    else if (factor === "property.hasAttachments") search.hasAttachments = true;
    else if (factor === "property.hasImage") search.hasImage = true;
    else if (isDateFilter(item)) {
      const range = getMemoDateRange(item);
      if (!range) return { filter: "(false)" };
      Object.assign(search, range);
    } else continue;
    structured = true;
  }
  return { filter: combineCELFilters(...expressions), search: structured ? search : undefined };
};

export const useMemoFilters = () => {
  const { filters } = useMemoFilterContext();
  return useMemo(() => buildMemoFilter(filters), [filters]);
};
