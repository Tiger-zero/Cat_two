import { Link } from "@usememos/ui";
import type { ReactNode } from "react";
import { useMemoFilterContext } from "@/contexts/MemoFilterContext";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useUserStats } from "@/hooks/useUserQueries";
import { useTranslate } from "@/utils/i18n";

interface Props {
  message: string;
  action?: string;
  onAction?: () => void;
  children?: ReactNode;
}

const EmptyLine = ({ message, action, onAction, children }: Props) => (
  <div className="flex w-full flex-wrap items-center justify-center gap-x-1 py-10 mu-body text-mu-text-secondary">
    <span>{message}</span>
    {children}
    {action && onAction && (
      <>
        <span aria-hidden="true">·</span>
        <Link render={<button type="button" onClick={onAction} />}>{action}</Link>
      </>
    )}
  </div>
);

export const FilteredEmptyLine = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const { filters, setFilters } = useMemoFilterContext();
  const day = filters.find((filter) => filter.factor === "displayTime");
  const hasOtherFilters = filters.some((filter) => filter.factor !== "displayTime");
  // The calendar counts all of the owner's notes, even when the list is narrowed by a tag or query.
  const { data } = useUserStats(user?.name, { enabled: !!day && hasOtherFilters });
  const count = day && hasOtherFilters ? (data?.dailyActivity?.createdCounts?.[day.value] ?? 0) : 0;

  return (
    <EmptyLine
      message={count > 0 ? t("memo.no-matches-on-day", { count }) : t("memo.no-matching-memos")}
      action={t("memo.clear-filters")}
      onAction={() => setFilters([])}
    >
      {day && count > 0 && <Link render={<button type="button" onClick={() => setFilters([day])} />}>{t("memo.view-all-on-day")}</Link>}
    </EmptyLine>
  );
};

export default EmptyLine;
