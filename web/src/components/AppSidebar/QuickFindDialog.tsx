import { Button, Dialog, Input, Textarea, Toggle, ToggleGroup } from "@usememos/ui";
import { HashIcon, SearchIcon, XIcon } from "lucide-react";
import { type ChangeEvent, type FormEvent, type KeyboardEvent, type RefObject, useId, useLayoutEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { useAppSidebar } from "@/contexts/AppSidebarContext";
import {
  getFilterSearch,
  isDateFilter,
  isSearchFilter,
  type MemoFilter,
  replaceFiltersByFactor,
  useMemoFilterContext,
} from "@/contexts/MemoFilterContext";
import useCurrentUser from "@/hooks/useCurrentUser";
import { buildMemoFilter } from "@/hooks/useMemoFilters";
import { ISO_DATE_FORMAT, parseCreatedRange } from "@/lib/calendar-utils";
import { combineCELFilters, isFilterTooLong } from "@/lib/cel-filter";
import { buildMemoCreatorFilter } from "@/lib/resource-names";
import { inAppTimeZone } from "@/lib/time-zone";
import { ROUTES } from "@/router/routes";
import { useTranslate } from "@/utils/i18n";

type QuickFindMode = "text" | "cel";

export const buildQuickFindFilters = (query: string, currentFilters: MemoFilter[], mode: QuickFindMode, untagged = false): MemoFilter[] => {
  const filters = currentFilters.filter((filter) => !isSearchFilter(filter));
  const trimmed = query.trim();
  if (trimmed) {
    if (mode === "cel") {
      filters.push({ factor: "celSearch", value: trimmed });
    } else {
      for (const value of new Set(trimmed.split(/\s+/))) {
        filters.push({ factor: "contentSearch", value });
      }
    }
  }
  return untagged ? replaceFiltersByFactor(filters, "untagged", [{ factor: "untagged", value: "" }]) : filters;
};

const readQuickFindQuery = (filters: MemoFilter[]): { query: string; mode: QuickFindMode } => {
  const celSearch = filters.find((filter) => filter.factor === "celSearch");
  if (celSearch) return { query: celSearch.value, mode: "cel" };
  return {
    query: filters
      .filter((filter) => filter.factor === "contentSearch")
      .map((filter) => filter.value)
      .join(" "),
    mode: "text",
  };
};

function QuickFindForm({ fieldRef }: { fieldRef: RefObject<HTMLInputElement | HTMLTextAreaElement | null> }) {
  const t = useTranslate();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const user = useCurrentUser();
  const onHome = pathname === ROUTES.HOME;
  const { filters, setFilters } = useMemoFilterContext();
  const { setQuickFindOpen } = useAppSidebar();
  // The popup mounts a new draft each time. Nothing touches history until submit.
  const [draft, setDraft] = useState<MemoFilter[]>(() => (onHome ? filters : []));
  const [initial] = useState(() => readQuickFindQuery(draft));
  const [query, setQuery] = useState(initial.query);
  const [mode, setMode] = useState(initial.mode);
  const [autoFocusField, setAutoFocusField] = useState(true);
  const [error, setError] = useState("");
  const previousMode = useRef(mode);
  const hintId = useId();
  const date = draft.find(isDateFilter);
  const [start, end] = date?.factor === "displayTime" ? [date.value, date.value] : (date?.value ?? "").split("..");
  const setRange = (from = "", to = "") => {
    setDraft([
      ...draft.filter((f) => !isDateFilter(f)),
      ...(from || to ? [{ factor: "createdRange" as const, value: from + ".." + to }] : []),
    ]);
    setError("");
  };
  const selectMonth = (offset: number) => {
    const month = inAppTimeZone().add(offset, "month");
    setRange(month.startOf("month").format(ISO_DATE_FORMAT), month.endOf("month").format(ISO_DATE_FORMAT));
  };

  useLayoutEffect(() => {
    const changedMode = previousMode.current !== mode;
    previousMode.current = mode;
    if (changedMode && autoFocusField) fieldRef.current?.focus();
  }, [autoFocusField, mode, fieldRef]);

  const submitQuery = (untagged = false) => {
    if (date?.factor === "createdRange" && !parseCreatedRange(date.value)) {
      setError(t("search.invalid-range"));
      return;
    }
    const nextFilters = buildQuickFindFilters(query, draft, mode, untagged);
    const expression = buildMemoFilter({ filters: nextFilters, includePinned: true });
    if (isFilterTooLong(combineCELFilters(buildMemoCreatorFilter(user?.name ?? ""), expression))) {
      setError(t("search.too-long"));
      return;
    }
    if (onHome) setFilters(nextFilters);
    else navigate(`${ROUTES.HOME}${getFilterSearch(nextFilters)}`);
    setQuickFindOpen(false);
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    submitQuery();
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    // Shift+Enter inserts a newline in an expression; every other Enter submits.
    if (event.key !== "Enter" || (mode === "cel" && event.shiftKey)) return;
    // Enter that commits an IME composition must not also submit the search.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    submitQuery();
  };

  const fieldProps = {
    ref: (element: HTMLInputElement | HTMLTextAreaElement | null) => {
      fieldRef.current = element;
    },
    value: query,
    onChange: (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
      setQuery(event.target.value);
      setError("");
    },
    onKeyDown: handleKeyDown,
  };

  return (
    <>
      <header className="flex items-center gap-3 px-5 pt-4 pb-1 sm:px-6">
        <Dialog.Title className="me-auto mu-title">{t("common.search")}</Dialog.Title>
        <ToggleGroup
          size="sm"
          className="shrink-0"
          aria-label={t("search.mode")}
          value={[mode]}
          onValueChange={([next]: string[]) => next && setMode(next as QuickFindMode)}
          // Keyboard choices keep focus on the switch; clicking a mode focuses its field.
          onKeyDownCapture={() => setAutoFocusField(false)}
          onClickCapture={() => setAutoFocusField(true)}
        >
          {(["text", "cel"] as const).map((value) => (
            <Toggle key={value} value={value}>
              {value === "cel" ? t("search.expression-mode") : t("search.text")}
            </Toggle>
          ))}
        </ToggleGroup>
        <Dialog.Close render={<Button variant="ghost" size="sm" icon={<XIcon />} aria-label={t("common.close")} />} />
      </header>
      <Dialog.Description className="mu-visually-hidden">{t("memo-feed.search")}</Dialog.Description>
      <form noValidate onSubmit={handleSubmit}>
        {mode === "cel" ? (
          <div className="space-y-3 px-5 py-4 sm:px-6">
            <Textarea
              {...fieldProps}
              rows={3}
              className="field-sizing-fixed max-h-[40dvh] resize-y font-mono"
              placeholder={'"work" in tags && !content.contains("GitHub")'}
              aria-label={t("search.expression")}
              aria-describedby={hintId}
            />
            <div className="min-w-0 space-y-1 mu-caption text-mu-text-secondary">
              <p id={hintId}>{t("search.keyboard-hint")}</p>
              <a
                href="https://github.com/Tiger-zero/Cat_two/blob/main/filter/README.md#sql-generation-notes"
                target="_blank"
                rel="noopener noreferrer"
                className="inline-block rounded-mu-sm border border-transparent mu-focus underline underline-offset-2 hover:text-mu-text"
              >
                {t("search.syntax-help")}
              </a>
            </div>
          </div>
        ) : (
          <div className="px-5 py-4 sm:px-6">
            <Input {...fieldProps} prefix={<SearchIcon />} placeholder={t("memo-feed.search")} aria-label={t("memo-feed.search")} />
          </div>
        )}
        <div className="space-y-4 px-5 pb-5 sm:px-6">
          <div className="space-y-2">
            <div className="flex items-center gap-1">
              <span className="me-auto mu-label">{t("search.created")}</span>
              <Button type="button" variant="ghost" size="sm" onClick={() => selectMonth(0)}>
                {t("search.this-month")}
              </Button>
              <Button type="button" variant="ghost" size="sm" onClick={() => selectMonth(-1)}>
                {t("search.last-month")}
              </Button>
              <Button type="button" variant="ghost" size="sm" onClick={() => setRange()} disabled={!date}>
                {t("search.any-time")}
              </Button>
            </div>
            <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-2">
              <Input type="date" aria-label={t("search.start-date")} value={start} onChange={(e) => setRange(e.target.value, end)} />
              <span aria-hidden="true" className="text-mu-text-secondary">
                –
              </span>
              <Input type="date" aria-label={t("search.end-date")} value={end ?? ""} onChange={(e) => setRange(start, e.target.value)} />
            </div>
          </div>
          <Button type="button" variant="ghost" size="sm" icon={<HashIcon />} onClick={() => submitQuery(true)}>
            {t("memo.filters.untagged")}
          </Button>
          {error && (
            <p role="alert" className="mu-body text-mu-danger">
              {error}
            </p>
          )}
        </div>
        <footer className="flex items-center gap-2 border-t border-mu-line bg-mu-canvas/65 px-5 py-3 sm:px-6">
          <Button
            type="button"
            variant="ghost"
            className="me-auto"
            onClick={() => {
              setDraft([]);
              setQuery("");
              setError("");
              fieldRef.current?.focus();
            }}
          >
            {t("memo.clear-filters")}
          </Button>
          <Dialog.Close render={<Button type="button">{t("common.cancel")}</Button>} />
          <Button variant="primary" type="submit" icon={<SearchIcon />}>
            {t("common.search")}
          </Button>
        </footer>
      </form>
    </>
  );
}

export default function QuickFindDialog() {
  const { quickFindOpen, setQuickFindOpen } = useAppSidebar();
  const fieldRef = useRef<HTMLInputElement | HTMLTextAreaElement>(null);
  return (
    <Dialog.Root open={quickFindOpen} onOpenChange={setQuickFindOpen}>
      {/* Anchored near the top, not centered, so switching modes grows the panel downward instead of shifting it. */}
      <Dialog.Popup
        variant="bare"
        sheet={false}
        initialFocus={fieldRef}
        className="w-xl self-start bg-mu-surface max-h-[88dvh] overflow-y-auto mt-[max(0px,calc(10dvh-var(--mu-space-6)))]"
      >
        <QuickFindForm fieldRef={fieldRef} />
      </Dialog.Popup>
    </Dialog.Root>
  );
}
