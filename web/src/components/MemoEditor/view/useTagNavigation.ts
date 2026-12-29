import { useLocation } from "react-router-dom";
import { isMemoResourcePath, resolveMemoListPage, withMemoTag } from "@/components/MemoView/navigation";
import { selectTagFilter, useMemoFilterContext } from "@/contexts/MemoFilterContext";
import useNavigateTo from "@/hooks/useNavigateTo";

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
      navigateTo(withMemoTag(resolveMemoListPage(location.state, parentPage), tag));
      return;
    }

    setFilters(selectTagFilter(filters, tag));
  };
}
