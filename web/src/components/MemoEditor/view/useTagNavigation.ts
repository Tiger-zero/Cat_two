import { useLocation } from "react-router-dom";
import { isMemoResourcePath, withMemoFilter } from "@/components/MemoView/navigation";
import { selectTagFilter, stringifyFilters, useMemoFilterContext } from "@/contexts/MemoFilterContext";
import useNavigateTo from "@/hooks/useNavigateTo";
import { Routes } from "@/router";

/**
 * What clicking a tag in a memo does. On a memo detail page it opens the collection the
 * memo came from, filtered by the tag. In a list it toggles the tag as the one tag filter.
 */
export function useTagNavigation(parentPage: string | undefined): (tag: string) => void {
  const location = useLocation();
  const navigateTo = useNavigateTo();
  const { filters, setFilters } = useMemoFilterContext();

  return (tag: string) => {
    if (isMemoResourcePath(location.pathname)) {
      navigateTo(withMemoFilter(parentPage || Routes.HOME, stringifyFilters([{ factor: "tagSearch", value: tag }])));
      return;
    }

    setFilters(selectTagFilter(filters, tag));
  };
}
