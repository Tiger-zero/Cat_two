import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useContext } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import MemoActionMenu from "@/components/MemoActionMenu";
import type { MemoEditorDraftProps } from "@/components/MemoEditor";
import { cacheService } from "@/components/MemoEditor/edit/services/cacheService";
import { ReviewAnnotationContext } from "@/components/MemoEditor/ReviewAnnotationContext";
import { DEVICE_PREFERENCES_KEY } from "@/hooks/useDevicePreferences";
import { type Memo, MemoSchema } from "@/types/proto/api/memo_service_pb";

const handlers = vi.hoisted(() => ({
  isInMemoDetailPage: false,
  handleTogglePinMemoBtnClick: vi.fn(),
  handleEditMemoClick: vi.fn(),
  handleCopyLink: vi.fn(),
  handleCopyContent: vi.fn(),
  handleCheckAllTaskListItemsClick: vi.fn(),
  handleUncheckAllTaskListItemsClick: vi.fn(),
  handleDeleteMemoClick: vi.fn(),
  confirmDeleteMemo: vi.fn(),
}));

vi.mock("@/components/ConfirmDialog", () => ({
  default: () => null,
}));

vi.mock("@/components/MemoEditor", () => ({
  MemoEditor: ({ draft, onConfirm }: MemoEditorDraftProps) => {
    const review = useContext(ReviewAnnotationContext);
    if (review)
      return (
        <button type="button" disabled={!review.pending && !review.expectedRevision} onClick={review.onConflict}>
          Check frozen request
        </button>
      );
    return (
      <button type="button" onClick={() => onConfirm?.("memos/new")} data-source={draft.annotationOf}>
        Save annotation
      </button>
    );
  },
}));

vi.mock("@/components/MemoActionMenu/hooks", () => ({
  useMemoActionHandlers: () => handlers,
}));

vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string) => key,
}));

const LocationProbe = () => {
  const location = useLocation();
  return (
    <output data-testid="location">
      {location.pathname}|{JSON.stringify(location.state)}
    </output>
  );
};

const openMenu = async (memo: Memo, props: { readonly?: boolean; parentPage?: string; hideSourcePreview?: boolean } = {}) => {
  render(
    <MemoryRouter initialEntries={["/explore"]}>
      <MemoActionMenu memo={memo} {...props} />
      <LocationProbe />
    </MemoryRouter>,
  );
  fireEvent.click(screen.getByRole("button", { name: "common.more" }));
  await screen.findByRole("menuitem", { name: "common.copy" });
};

const menuItemLabels = () => screen.getAllByRole("menuitem").map((item) => item.textContent);

const memoOf = (fields: Parameters<typeof create<typeof MemoSchema>>[1] = {}) => create(MemoSchema, { name: "memos/1", ...fields });

describe("MemoActionMenu", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    handlers.isInMemoDetailPage = false;
  });

  it("groups an owner's memo actions by what they do to the card and puts Delete last, with no Move entry", async () => {
    await openMenu(memoOf());
    expect(menuItemLabels()).toEqual([
      "common.edit",
      "memo.annotation.annotate",
      "common.pin",
      "common.open",
      "common.copy",
      "common.delete",
    ]);
    const separators = screen.getAllByRole("separator");
    expect(separators[separators.length - 1].nextElementSibling).toBe(screen.getByRole("menuitem", { name: "common.delete" }));
  });

  it.each([false, true])("opens an independent annotation draft for this note (source hidden: %s)", async (hideSourcePreview) => {
    const source = memoOf({ name: "memos/source", snippet: "Original thought" });
    await openMenu(source, { hideSourcePreview });
    fireEvent.click(screen.getByRole("menuitem", { name: "memo.annotation.annotate" }));
    const dialog = await screen.findByRole("dialog", { name: "memo.annotation.annotate" });
    expect(dialog).toHaveAccessibleDescription(`memo.annotation.from · ${hideSourcePreview ? source.name : source.snippet}`);
    const save = screen.getByRole("button", { name: "Save annotation" });
    expect(save).toHaveAttribute("data-source", source.name);
    fireEvent.click(save);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it.each([
    false,
    true,
  ])("recovers a separate review draft from its source without permitting a new submission (pending: %s)", async (pending) => {
    const source = memoOf({ creator: "users/1", snippet: "Old source" });
    const ordinary = "users/1-annotation:memos/1";
    const recovered = "users/1-review-annotation:memos/1";
    cacheService.saveNow(ordinary, { content: "ordinary", attachments: [] });
    cacheService.saveNow(recovered, {
      content: "review",
      attachments: [],
      createAttempt: pending
        ? { id: "frozen", memo: memoOf({ annotationOf: source.name }), review: { day: "2026-02-01", expectedRevision: "old" } }
        : undefined,
    });
    await openMenu(source);
    fireEvent.click(screen.getByRole("menuitem", { name: "memo.annotation.annotate" }));
    const ordinaryEditor = await screen.findByText("Save annotation");
    fireEvent.click(await screen.findByText("review-annotation.recover"));
    const check = await screen.findByText("Check frozen request");
    if (pending) {
      expect(check).toBeEnabled();
      fireEvent.click(check);
    }
    expect(check).toBeDisabled();
    expect(ordinaryEditor).toBeInTheDocument();
    expect(cacheService.load(ordinary)).toBe("ordinary");
    expect(cacheService.load(recovered)).toBe("review");
  });

  it("does not offer recovery for a hidden source", async () => {
    cacheService.saveNow("users/1-review-annotation:memos/1", { content: "private", attachments: [] });
    await openMenu(memoOf({ creator: "users/1" }), { hideSourcePreview: true });
    fireEvent.click(screen.getByRole("menuitem", { name: "memo.annotation.annotate" }));
    await screen.findByText("Save annotation");
    expect(screen.queryByText("review-annotation.recover")).toBeNull();
  });

  it("offers history for editable comments with a revision", async () => {
    await openMenu(memoOf({ revision: "1:3", parent: "memos/other" }));
    expect(menuItemLabels()).toContain("memo-history.title");
  });

  it.each([{ hideSourcePreview: true }, { readonly: true }])("keeps history hidden for %o", async (props) => {
    await openMenu(memoOf({ revision: "1:3" }), props);
    expect(menuItemLabels()).not.toContain("memo-history.title");
  });

  it("respects the device history preference", async () => {
    localStorage.setItem(DEVICE_PREFERENCES_KEY, JSON.stringify({ memoHistory: false }));
    await openMenu(memoOf({ revision: "1:3" }));
    expect(menuItemLabels()).not.toContain("memo-history.title");
  });

  it("offers Unpin on a pinned memo", async () => {
    await openMenu(memoOf({ pinned: true }));
    fireEvent.click(screen.getByRole("menuitem", { name: "common.unpin" }));
    expect(handlers.handleTogglePinMemoBtnClick).toHaveBeenCalledOnce();
  });

  it("opens the memo through a real link that keeps the origin page", async () => {
    await openMenu(memoOf(), { parentPage: "/explore" });
    const open = screen.getByRole("menuitem", { name: "common.open" });
    expect(open.tagName).toBe("A");
    expect(open).toHaveAttribute("href", "/memos/1");

    fireEvent.click(open);
    expect(screen.getByTestId("location")).toHaveTextContent('/memos/1|{"from":"/explore"}');
  });

  it("hides Open on the memo's own page", async () => {
    handlers.isInMemoDetailPage = true;
    await openMenu(memoOf());
    expect(menuItemLabels()).toEqual(["common.edit", "memo.annotation.annotate", "common.pin", "common.copy", "common.delete"]);
  });

  it.each([
    [true, "memo.task-actions.check-all", "handleCheckAllTaskListItemsClick"],
    [false, "memo.task-actions.uncheck-all", "handleUncheckAllTaskListItemsClick"],
  ] as const)("shows one task action right after Edit (open tasks: %s)", async (hasIncompleteTasks, label, handler) => {
    await openMenu(memoOf({ property: { hasTaskList: true, hasIncompleteTasks } }));
    expect(menuItemLabels().slice(0, 3)).toEqual(["common.edit", label, "memo.annotation.annotate"]);
    fireEvent.click(screen.getByRole("menuitem", { name: label }));
    expect(handlers[handler]).toHaveBeenCalledOnce();
  });

  it.each([
    ["memo.copy-link", "handleCopyLink"],
    ["memo.copy-content", "handleCopyContent"],
  ] as const)("runs %s from the Copy submenu", async (label, handler) => {
    await openMenu(memoOf());
    fireEvent.click(screen.getByRole("menuitem", { name: "common.copy" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: label }));
    expect(handlers[handler]).toHaveBeenCalledOnce();
  });

  it("gives a viewer Open and Copy only", async () => {
    await openMenu(memoOf(), { readonly: true });
    expect(menuItemLabels()).toEqual(["common.open", "common.copy"]);
  });

  it.each([
    [false, ["common.edit", "common.copy", "common.delete"]],
    [true, ["common.edit", "memo.task-actions.check-all", "common.copy", "common.delete"]],
  ] as const)("shows comment actions without Open, Pin or More (tasks: %s)", async (hasTaskList, labels) => {
    await openMenu(memoOf({ name: "memos/2", parent: "memos/1", property: { hasTaskList, hasIncompleteTasks: hasTaskList } }));
    expect(menuItemLabels()).toEqual(labels);

    fireEvent.click(screen.getByRole("menuitem", { name: "common.delete" }));
    expect(handlers.handleDeleteMemoClick).toHaveBeenCalledOnce();
    expect(handlers.confirmDeleteMemo).not.toHaveBeenCalled();
  });

  it("gives a read-only comment only Copy", async () => {
    await openMenu(memoOf({ name: "memos/2", parent: "memos/1" }), { readonly: true });
    expect(menuItemLabels()).toEqual(["common.copy"]);
  });

  it("is a quiet compact control that takes the accent fill while open", async () => {
    const memo = create(MemoSchema, { name: "memos/1", pinned: false });
    render(
      <MemoryRouter>
        <MemoActionMenu memo={memo} />
      </MemoryRouter>,
    );

    const trigger = screen.getByRole("button", { name: "common.more" });
    expect(trigger).toHaveClass("mu-button", "mu-button-ghost", "mu-button-icon", "mu-s-sm");
    expect(trigger.className).not.toMatch(/ring-/);
    expect(trigger).toHaveAttribute("aria-haspopup", "menu");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(trigger.querySelector(".lucide-ellipsis-vertical")).not.toBeNull();

    fireEvent.click(trigger);

    await waitFor(() => expect(trigger).toHaveAttribute("aria-expanded", "true"));
    expect(trigger).toHaveAttribute("data-popup-open");
    expect(await screen.findByRole("menuitem", { name: "common.pin" })).toBeInTheDocument();
  });
});
