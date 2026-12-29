import { act, createEvent, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import QuickFindDialog from "@/components/AppSidebar/QuickFindDialog";
import MemoFilters from "@/components/MemoFilters";
import { AppSidebarProvider, useAppSidebar } from "@/contexts/AppSidebarContext";
import { type MemoFilter } from "@/contexts/MemoFilterContext";

const state = vi.hoisted(() => ({
  filters: [] as MemoFilter[],
  setFilters: vi.fn(),
  removeFilter: vi.fn(),
}));

vi.mock("@/contexts/MemoFilterContext", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/contexts/MemoFilterContext")>();
  return {
    ...actual,
    useMemoFilterContext: () => ({
      filters: state.filters,
      setFilters: state.setFilters,
      removeFilter: state.removeFilter,
    }),
  };
});

vi.mock("@/hooks/useCurrentUser", () => ({ default: () => ({ name: "users/test" }) }));

vi.mock("@/hooks/useUserQueries", () => ({ useTagCounts: () => ({ data: { work: 3, "work/project": 2, old: 1 } }) }));

vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string) => key,
}));

const Harness = () => {
  const location = useLocation();
  const { setQuickFindOpen } = useAppSidebar();

  return (
    <>
      <output data-testid="path">{`${location.pathname}${location.search}`}</output>
      <button type="button" onClick={() => setQuickFindOpen(true)}>
        Open Quick Find
      </button>
      <QuickFindDialog />
      <MemoFilters />
    </>
  );
};

describe("Quick Find navigation", () => {
  beforeEach(() => {
    sessionStorage.clear();
    state.filters = [];
    state.setFilters.mockClear();
    state.removeFilter.mockClear();
  });

  const renderSearch = (initialEntry = "/") => {
    const router = createMemoryRouter(
      [
        {
          path: "*",
          element: (
            <AppSidebarProvider>
              <Harness />
            </AppSidebarProvider>
          ),
        },
      ],
      { initialEntries: [initialEntry] },
    );
    render(<RouterProvider router={router} />);
    return router;
  };
  const openQuickFind = () => fireEvent.click(screen.getByRole("button", { name: "Open Quick Find" }));

  it("focuses the query on open and returns to the trigger when dismissed", async () => {
    renderSearch();
    const trigger = screen.getByRole("button", { name: "Open Quick Find" });
    act(() => trigger.focus());
    fireEvent.click(trigger);

    const dialog = within(await screen.findByRole("dialog", { name: "common.search" }));
    await waitFor(() => expect(dialog.getByRole("textbox")).toHaveFocus());
    fireEvent.click(dialog.getByRole("button", { name: "common.close" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(state.setFilters).not.toHaveBeenCalled();
  });

  it("submits a text query from the input's search action", async () => {
    renderSearch();
    openQuickFind();
    fireEvent.change(await screen.findByRole("textbox"), { target: { value: "roadmap" } });
    fireEvent.click(screen.getByRole("button", { name: "common.search" }));

    expect(state.setFilters).toHaveBeenCalledWith([{ factor: "contentSearch", value: "roadmap" }]);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("resets an open draft when the user goes back to an earlier search", async () => {
    const router = renderSearch();
    await act(() => router.navigate("/?filter=contentSearch%3Awork"));
    state.filters = [{ factor: "contentSearch", value: "work" }];
    openQuickFind();
    fireEvent.change(await screen.findByRole("textbox"), { target: { value: "draft" } });
    state.filters = [];
    await act(() => router.navigate(-1));
    expect(screen.getByRole("textbox")).toHaveValue("");
    expect(state.setFilters).not.toHaveBeenCalled();
  });

  it("stages the creation range, rejects incomplete and reversed dates, and replaces a calendar day", async () => {
    state.filters = [{ factor: "displayTime", value: "2024-01-02" }];
    renderSearch();
    openQuickFind();
    const from = await screen.findByLabelText("search.start-date");
    const to = screen.getByLabelText("search.end-date");
    const submit = screen.getByRole("button", { name: "common.search" });
    expect(from).toHaveValue("2024-01-02");
    fireEvent.change(from, { target: { value: "2024-02-29" } });
    fireEvent.click(submit);
    expect(screen.getByRole("alert")).toHaveTextContent("search.invalid-range");
    fireEvent.change(to, { target: { value: "" } });
    fireEvent.click(submit);
    expect(state.setFilters).not.toHaveBeenCalled();
    fireEvent.change(to, { target: { value: "2024-03-01" } });
    fireEvent.click(submit);
    expect(state.setFilters).toHaveBeenCalledWith([{ factor: "createdRange", value: "2024-02-29..2024-03-01" }]);
  });

  it("submits equal endpoints as one calendar day", async () => {
    renderSearch();
    openQuickFind();
    for (const field of ["search.start-date", "search.end-date"]) {
      fireEvent.change(await screen.findByLabelText(field), { target: { value: "2024-02-29" } });
    }
    fireEvent.click(screen.getByRole("button", { name: "common.search" }));
    expect(state.setFilters).toHaveBeenCalledWith([{ factor: "displayTime", value: "2024-02-29" }]);
  });

  it("marks a broken day from an old link and blocks submission until fixed or cleared", async () => {
    state.filters = [{ factor: "displayTime", value: "2025-02-29" }];
    renderSearch();
    expect(screen.getByText("search.invalid-date")).toBeVisible();
    openQuickFind();
    const submit = await screen.findByRole("button", { name: "common.search" });
    fireEvent.click(submit);
    expect(screen.getByRole("alert")).toHaveTextContent("search.invalid-range");
    expect(state.setFilters).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "search.any-time" }));
    fireEvent.click(submit);
    expect(state.setFilters).toHaveBeenCalledWith([]);
  });

  it("checks the final CEL length including owner and date without committing the draft", async () => {
    renderSearch();
    openQuickFind();
    fireEvent.click(screen.getByRole("button", { name: "search.expression-mode" }));
    const expression = await screen.findByRole("textbox");
    fireEvent.change(expression, { target: { value: "甲".repeat(8170) } });
    fireEvent.click(screen.getByRole("button", { name: "common.search" }));
    expect(screen.getByRole("alert")).toHaveTextContent("search.too-long");
    expect(state.setFilters).not.toHaveBeenCalled();
    expect(expression).toHaveValue("甲".repeat(8170));
  });

  it("applies untagged in the feed while preserving the date and typed search", async () => {
    const date = { factor: "displayTime", value: "2026-11-21" } as const;
    state.filters = [date, { factor: "tagSearch", value: "work" }, { factor: "contentSearch", value: "old" }];
    const router = renderSearch();
    openQuickFind();
    fireEvent.change(await screen.findByRole("textbox"), { target: { value: "roadmap" } });
    fireEvent.click(screen.getByRole("checkbox", { name: "memo.filters.untagged" }));
    expect(state.setFilters).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "common.search" }));

    expect(router.state.location.pathname).toBe("/");
    expect(state.setFilters).toHaveBeenCalledWith([date, { factor: "untagged", value: "" }, { factor: "contentSearch", value: "roadmap" }]);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("only applies tag branches and media when submitted, and discards edits on cancel", async () => {
    state.filters = [
      { factor: "includeAny", value: "work" },
      { factor: "excludeAny", value: "old" },
    ];
    renderSearch();
    openQuickFind();
    const dialog = within(await screen.findByRole("dialog"));
    fireEvent.click(dialog.getByRole("button", { name: "memo.filters.has-image" }));
    fireEvent.click(dialog.getByRole("button", { name: "memo.filters.has-attachments" }));
    fireEvent.click(dialog.getByRole("checkbox", { name: "memo.filters.untagged" }));
    expect(dialog.queryByRole("combobox", { name: "search.include-any" })).toBeNull();
    fireEvent.click(dialog.getByRole("button", { name: "common.cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(state.setFilters).not.toHaveBeenCalled();
    openQuickFind();
    const reopened = within(await screen.findByRole("dialog"));
    expect(reopened.getByRole("checkbox", { name: "memo.filters.untagged" })).not.toBeChecked();
    expect(reopened.getByRole("button", { name: "memo.filters.has-image" })).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(reopened.getByRole("button", { name: "memo.filters.has-link" }));
    fireEvent.click(reopened.getByRole("button", { name: "common.search" }));
    expect(state.setFilters).toHaveBeenCalledWith([...state.filters, { factor: "property.hasLink", value: "" }]);
  });

  it("renders untagged as a removable facet", () => {
    const date = { factor: "displayTime", value: "2026-11-21" } as const;
    state.filters = [{ factor: "untagged", value: "" }, date];
    renderSearch();
    expect(screen.getByText("memo.filters.untagged")).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole("button", { name: "memo.filters.remove" })[0]);
    const predicate = state.removeFilter.mock.calls[0][0];
    expect(state.filters.filter((filter) => !predicate(filter))).toEqual([date]);
  });

  it("preserves the draft when changing modes and submits CEL with Enter", async () => {
    renderSearch();
    openQuickFind();
    fireEvent.change(await screen.findByRole("textbox"), { target: { value: "pinned || has_link" } });
    fireEvent.click(screen.getByRole("button", { name: "search.expression-mode" }));
    const expression = screen.getByRole("textbox");
    expect(expression.tagName).toBe("TEXTAREA");
    expect(expression).toHaveValue("pinned || has_link");
    expect(expression).toHaveFocus();
    fireEvent.keyDown(expression, { key: "Enter", shiftKey: true });
    expect(state.setFilters).not.toHaveBeenCalled();
    fireEvent.keyDown(expression, { key: "Enter" });
    expect(state.setFilters).toHaveBeenCalledWith([{ factor: "celSearch", value: "pinned || has_link" }]);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("moves keyboard focus across the mode switch without losing the draft", async () => {
    renderSearch();
    openQuickFind();
    fireEvent.change(await screen.findByRole("textbox"), { target: { value: "pinned" } });
    const textMode = screen.getByRole("button", { name: "search.text" });
    act(() => textMode.focus());
    fireEvent.keyDown(textMode, { key: "ArrowRight" });
    const expressionMode = screen.getByRole("button", { name: "search.expression-mode" });
    await waitFor(() => expect(expressionMode).toHaveFocus());
    // Arrow keys move focus; pressing a mode chooses it.
    expect(textMode).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(expressionMode);
    expect(expressionMode).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("textbox")).toHaveValue("pinned");
  });

  it("restores the expression from its chip and discards cancelled changes", async () => {
    state.filters = [
      { factor: "celSearch", value: "pinned\n || has_code" },
      { factor: "tagSearch", value: "work" },
    ];
    renderSearch();
    openQuickFind();
    const expression = await screen.findByRole("textbox");
    expect(expression).toHaveValue("pinned\n || has_code");
    expect(screen.getByRole("button", { name: "search.expression-mode" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.change(expression, { target: { value: "has_link" } });
    fireEvent.keyDown(expression, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(state.setFilters).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "search.edit-query" }));
    expect(await screen.findByRole("textbox")).toHaveValue("pinned\n || has_code");
    fireEvent.click(screen.getByRole("button", { name: "search.text" }));
    expect(screen.getByRole("textbox")).toHaveValue("pinned || has_code");
    fireEvent.click(screen.getByRole("button", { name: "search.expression-mode" }));
    expect(screen.getByRole("textbox")).toHaveValue("pinned\n || has_code");
  });

  it.each(["text", "cel"])("ignores Enter during IME composition in %s mode", async (mode) => {
    renderSearch();
    openQuickFind();
    if (mode === "cel") fireEvent.click(screen.getByRole("button", { name: "search.expression-mode" }));
    const input = await screen.findByRole("textbox");
    fireEvent.change(input, { target: { value: "pinned" } });
    const composingEnter = createEvent.keyDown(input, { key: "Enter", isComposing: true });
    const legacyComposingEnter = createEvent.keyDown(input, { key: "Enter", keyCode: 229 });
    fireEvent(input, composingEnter);
    fireEvent(input, legacyComposingEnter);
    expect(composingEnter.defaultPrevented).toBe(false);
    expect(legacyComposingEnter.defaultPrevented).toBe(false);
    expect(state.setFilters).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("removes only CEL using the chip remove button", async () => {
    state.filters = [
      { factor: "celSearch", value: "pinned" },
      { factor: "tagSearch", value: "work" },
    ];
    renderSearch();
    openQuickFind();
    fireEvent.keyDown(await screen.findByRole("textbox"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    const [removeCel] = screen.getAllByRole("button", { name: "memo.filters.remove" });
    fireEvent.click(removeCel);
    const predicate = state.removeFilter.mock.calls[0][0];
    expect(state.filters.filter((filter) => !predicate(filter))).toEqual([{ factor: "tagSearch", value: "work" }]);
  });

  it.each(["/setting", "/trash", "/memos/abc"])("searches from %s into the personal feed in one history step", async (from) => {
    state.filters = [
      { factor: "tagSearch", value: "old" },
      { factor: "contentSearch", value: "stale" },
    ];
    const router = renderSearch(from);
    openQuickFind();
    const input = await screen.findByRole("textbox");
    expect(input).toHaveValue("");
    fireEvent.change(input, { target: { value: "roadmap" } });
    fireEvent.submit(input.closest("form")!);

    await waitFor(() => expect(screen.getByTestId("path")).toHaveTextContent("/?filter=contentSearch%3Aroadmap"));
    expect(state.setFilters).not.toHaveBeenCalled();

    await act(async () => {
      await router.navigate(-1);
    });

    expect(screen.getByTestId("path")).toHaveTextContent(from);
  });
});
