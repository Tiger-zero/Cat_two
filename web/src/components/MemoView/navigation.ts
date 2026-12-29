import { parsePath } from "react-router-dom";
import { parseFilterQuery, selectTagFilter, stringifyFilters } from "@/contexts/MemoFilterContext";
import { ROUTES } from "@/router/routes";

export interface MemoNavigationState {
  from: string;
  listPage?: string;
}

interface ResolveMemoParentPageOptions {
  explicitParentPage?: string;
  pathname: string;
  search: string;
  memoName: string;
}

const normalizePathname = (pathname: string): string => {
  const normalized = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  return normalized.toLowerCase();
};

/** Whether the current route is a canonical Memo detail page. */
export const isMemoResourcePath = (pathname: string): boolean => {
  const normalizedPath = normalizePathname(pathname);
  const directMemoPrefix = "/memos/";
  if (!normalizedPath.startsWith(directMemoPrefix)) return false;
  const memoID = normalizedPath.slice(directMemoPrefix.length);
  return memoID.length > 0 && !memoID.includes("/");
};

export const createMemoNavigationState = (from: string, listPage?: string): MemoNavigationState => ({ from, listPage });

/** Reads the origin page out of router state; without one, a detail returns to its collection. */
export const resolveMemoDetailOrigin = (state: unknown): string => {
  const value = state && typeof state === "object" ? (state as { from?: unknown }) : undefined;
  const explicitParentPage = typeof value?.from === "string" ? value.from : undefined;
  return explicitParentPage || ROUTES.HOME;
};

/** Whether the current route is the canonical detail page for this memo. */
export const isMemoDetailPath = (pathname: string, memoName: string): boolean =>
  normalizePathname(pathname) === `/${memoName}`.toLowerCase();

/**
 * Captures the list page that opened a memo so canonical detail routes can
 * return to the real collection lens instead of assuming Home.
 */
export const resolveMemoParentPage = ({ explicitParentPage, pathname, search, memoName }: ResolveMemoParentPageOptions): string => {
  if (explicitParentPage !== undefined) return explicitParentPage || ROUTES.HOME;
  if (isMemoDetailPath(pathname, memoName)) return ROUTES.HOME;
  return `${pathname}${search}`;
};

/** A related memo returns to another detail, but its tags still filter the original feed. */
export const resolveMemoListPage = (state: MemoNavigationState | null, parentPage?: string): string => {
  const page = state?.listPage ?? parentPage;
  return typeof page === "string" && parsePath(page).pathname === ROUTES.HOME ? page : ROUTES.HOME;
};

export const withMemoTag = (page: string, tag: string): string => {
  const params = new URLSearchParams(parsePath(page).search);
  const filters = parseFilterQuery(params.get("filter"));
  params.set("filter", stringifyFilters(selectTagFilter(filters, tag, false)));
  return `${ROUTES.HOME}?${params}`;
};
