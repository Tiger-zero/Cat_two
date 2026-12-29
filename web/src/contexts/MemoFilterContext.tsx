import { uniqBy } from "lodash-es";
import { createContext, type ReactNode, useCallback, useContext, useMemo } from "react";
import { useLocation, useSearchParams } from "react-router-dom";
import { getLocalDayTimestampRange, parseCreatedRange } from "@/lib/calendar-utils";

export type FilterFactor =
  | "tagSearch"
  | "includeAny"
  | "excludeAny"
  | "untagged"
  | "source"
  | "contentSearch"
  | "celSearch"
  | "displayTime"
  | "createdRange"
  | "pinned"
  | "property.hasLink"
  | "property.hasTaskList"
  | "property.hasCode"
  | "property.hasAttachments"
  | "property.hasImage";

export interface MemoFilter {
  factor: FilterFactor;
  value: string;
}

export const getMemoFilterKey = (filter: MemoFilter): string => `${filter.factor}:${filter.value}`;

export const isPositiveTagFilter = ({ factor }: MemoFilter) => factor === "tagSearch" || factor === "includeAny";
export const isTagFilter = (filter: MemoFilter) => isPositiveTagFilter(filter) || filter.factor === "excludeAny";
export const isDateFilter = ({ factor }: MemoFilter) => factor === "displayTime" || factor === "createdRange";

export const getMemoDateRange = ({ factor, value }: MemoFilter) =>
  factor === "createdRange" ? parseCreatedRange(value) : getLocalDayTimestampRange(value);

export function selectTagFilter(filters: MemoFilter[], tag: string, toggle = true): MemoFilter[] {
  const active = filters.filter(isPositiveTagFilter);
  const next = filters.filter((f) => !isPositiveTagFilter(f) && f.factor !== "untagged");
  if (!toggle || active.length !== 1 || active[0].value !== tag) next.push({ factor: "tagSearch", value: tag });
  return next;
}

// A URL can contain old and new facets. Only mutually exclusive modes replace one another.
const normalizeFilters = (filters: MemoFilter[]): MemoFilter[] => {
  const date = filters.findLast(isDateFilter);
  const untagged = filters.findLast((f) => isPositiveTagFilter(f) || f.factor === "untagged")?.factor === "untagged";
  const normalized = uniqBy(
    filters.filter((f) => {
      if (isDateFilter(f)) return f === date;
      return untagged ? !isPositiveTagFilter(f) : f.factor !== "untagged";
    }),
    getMemoFilterKey,
  );
  // Quick Find and old URLs may represent a calendar day as an inclusive range.
  if (date?.factor === "createdRange") {
    const [start, end] = date.value.split("..");
    if (start === end && parseCreatedRange(date.value)) normalized[normalized.indexOf(date)] = { factor: "displayTime", value: start };
  }
  return normalized;
};

export const parseFilterQuery = (query: string | null): MemoFilter[] => {
  if (!query) return [];
  const filters: MemoFilter[] = [];
  for (const entry of query.split(",")) {
    const separator = entry.indexOf(":");
    const factor = separator === -1 ? entry : entry.slice(0, separator);
    if (!factor || factor === "property.hasLocation" || factor === "visibility") continue;
    let value = separator === -1 || factor === "untagged" ? "" : entry.slice(separator + 1);
    try {
      value = decodeURIComponent(value);
    } catch {
      // A literal percent in an older link must not discard the other conditions.
    }
    filters.push({ factor: factor as FilterFactor, value });
  }
  return normalizeFilters(filters);
};

export const stringifyFilters = (filters: MemoFilter[]): string => {
  return filters.map((filter) => `${filter.factor}:${encodeURIComponent(filter.value)}`).join(",");
};

/** The `?filter=` search string that carries these filters in a URL, or "" when there are none. */
export const getFilterSearch = (filters: MemoFilter[]): string => {
  const filterQuery = stringifyFilters(filters);
  return filterQuery ? `?${new URLSearchParams({ filter: filterQuery })}` : "";
};

/** Search filters carry the user's query itself (plain words or a CEL expression), as opposed to facets. */
export const isSearchFilter = (filter: MemoFilter): boolean => filter.factor === "contentSearch" || filter.factor === "celSearch";

export const replaceFiltersByFactor = (filters: MemoFilter[], factor: FilterFactor, replacements: MemoFilter[]): MemoFilter[] =>
  normalizeFilters([...filters.filter((filter) => filter.factor !== factor), ...replacements]);

interface MemoFilterContextValue {
  filters: MemoFilter[];
  setFilters: (filters: MemoFilter[], options?: { replace?: boolean }) => void;
  removeFilter: (predicate: (f: MemoFilter) => boolean) => void;
}

const MemoFilterContext = createContext<MemoFilterContextValue | null>(null);

export function MemoFilterProvider({ children }: { children: ReactNode }) {
  const [searchParams, setSearchParams] = useSearchParams();
  const { state } = useLocation();
  // Navigation, reloads and browser history all read the same source of truth.
  const query = searchParams.get("filter");
  const filters = useMemo(() => parseFilterQuery(query), [query]);

  const setFilters = useCallback(
    (next: MemoFilter[], { replace = false } = {}) => {
      const value = stringifyFilters(normalizeFilters(next));
      if (value === (query ?? "")) return;
      const params = new URLSearchParams(searchParams);
      if (value) params.set("filter", value);
      else params.delete("filter");
      setSearchParams(params, { replace, state });
    },
    [query, searchParams, setSearchParams, state],
  );
  const removeFilter = useCallback(
    (predicate: (f: MemoFilter) => boolean) => setFilters(filters.filter((f) => !predicate(f))),
    [filters, setFilters],
  );
  const value = useMemo(() => ({ filters, setFilters, removeFilter }), [filters, setFilters, removeFilter]);

  return <MemoFilterContext.Provider value={value}>{children}</MemoFilterContext.Provider>;
}

export function useMemoFilterContext() {
  const context = useContext(MemoFilterContext);
  if (!context) {
    throw new Error("useMemoFilterContext must be used within MemoFilterProvider");
  }
  return context;
}

const NO_TERMS: string[] = [];

/**
 * The words of the active plain-text search, in the order the user typed them. Safe outside a
 * provider (share previews, tests), where there is no search and therefore nothing to match.
 */
export function useContentSearchTerms(): string[] {
  const filters = useContext(MemoFilterContext)?.filters;
  return useMemo(() => {
    const terms = (filters ?? []).filter((filter) => filter.factor === "contentSearch").map((filter) => filter.value);
    return terms.length > 0 ? terms : NO_TERMS;
  }, [filters]);
}
