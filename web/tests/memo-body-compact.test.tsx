import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CLAMP_PREVIEW_HEIGHT_PX, CLAMP_TRIGGER_HEIGHT_PX } from "@/components/ClampedSection";
import { MemoPreview } from "@/components/MemoPreview";
import MemoBody from "@/components/MemoView/components/MemoBody";
import { MemoSchema } from "@/types/proto/api/memo_service_pb";

const mockState = vi.hoisted(() => ({
  memo: {
    name: "memos/1",
    content: "",
    relations: [],
    attachments: [],
    reactions: [] as Array<{ reactionType: string; creator: string }>,
  },
  blurred: false,
  showBlurredContent: false,
  toggleBlurVisibility: vi.fn(),
  reactionClick: vi.fn(),
}));

vi.mock("@/utils/i18n", () => ({
  findNearestMatchedLanguage: (language: string) => language || "en",
  useTranslate: () => (key: string) => key,
}));

vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ userTagsSetting: { tags: { private: { blurContent: true } } } }) }));

vi.mock("@/hooks/useCurrentUser", () => ({ default: () => undefined }));

vi.mock("@/components/MemoEditor/MemoEditor", () => ({
  MemoEditor: ({ name }: { name: string }) => <div data-testid="memo-text">{mockState.memo.content ?? name}</div>,
}));

vi.mock("@/hooks/useMemoQueries", () => ({
  useUpdateMemo: () => ({ mutate: vi.fn() }),
}));

vi.mock("@/components/MemoMetadata", () => ({
  AttachmentGallery: () => <div data-testid="attachment-gallery" />,
  MemoMetadataRows: () => <div data-testid="attachment-rows" />,
}));

vi.mock("@/components/MemoReactionListView", () => ({
  MemoReactionListView: ({ memo }: { memo: { reactions: unknown[] } }) =>
    memo.reactions.length > 0 ? (
      <button type="button" aria-label="memo-reaction" onClick={mockState.reactionClick}>
        Reaction
      </button>
    ) : null,
}));

vi.mock("@/components/MemoView/MemoViewContext", () => ({
  useMemoViewContext: () => ({
    memo: mockState.memo,
    parentPage: "",
    showBlurredContent: mockState.showBlurredContent,
    blurred: mockState.blurred,
    readonly: false,
    openEditor: vi.fn(),
    openPreview: vi.fn(),
    toggleBlurVisibility: mockState.toggleBlurVisibility,
  }),
}));

const createMemo = (content: string, reactions: Array<{ reactionType: string; creator: string }> = []) => ({
  name: "memos/1",
  content,
  relations: [],
  attachments: [],
  reactions,
});

afterEach(() => {
  mockState.blurred = false;
  mockState.showBlurredContent = false;
  mockState.toggleBlurVisibility.mockReset();
  mockState.reactionClick.mockReset();
  vi.restoreAllMocks();
});

describe("<MemoBody /> compact body clamp", () => {
  it("keeps a buffer between the preview height and the fold trigger", () => {
    expect(CLAMP_TRIGGER_HEIGHT_PX).toBeGreaterThan(CLAMP_PREVIEW_HEIGHT_PX);
  });

  it("folds tall compact bodies and keeps them expanded across content changes", async () => {
    // jsdom has no layout; report every element as taller than the fold trigger.
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(CLAMP_TRIGGER_HEIGHT_PX + 100);

    mockState.memo = createMemo("line 1\nline 2");
    const { rerender } = render(<MemoBody compact={true} />);

    await waitFor(() => expect(screen.getByRole("button", { name: /memo\.show-more/ })).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: /memo\.show-more/ }));
    expect(screen.getByRole("button", { name: /memo\.show-less/ })).toBeInTheDocument();

    mockState.memo = createMemo("line 1\nline 2 updated");
    rerender(<MemoBody compact={true} />);

    expect(screen.getByRole("button", { name: /memo\.show-less/ })).toBeInTheDocument();
  });

  it("renders no text view for a memo of attachments alone", () => {
    mockState.memo = createMemo("  \n");
    const { rerender } = render(<MemoBody />);
    expect(screen.queryByTestId("memo-text")).not.toBeInTheDocument();

    mockState.memo = createMemo("A caption");
    rerender(<MemoBody />);
    expect(screen.getByTestId("memo-text")).toHaveTextContent("A caption");
  });

  it("renders no clamp when compact is off", () => {
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(CLAMP_TRIGGER_HEIGHT_PX + 100);

    mockState.memo = createMemo("tall content");
    render(<MemoBody compact={false} />);

    expect(screen.queryByRole("button", { name: /memo\.show-more/ })).toBeNull();
  });

  it("renders the sensitive-content action as a button", () => {
    mockState.blurred = true;
    mockState.memo = createMemo("sensitive content");

    render(<MemoBody compact={false} />);

    const revealButton = screen.getByRole("button", { name: "memo.click-to-show-sensitive-content" });
    expect(revealButton.className).not.toMatch(/ring-/);

    fireEvent.click(revealButton);
    expect(mockState.toggleBlurVisibility).toHaveBeenCalledOnce();
  });

  it.each([false, true])("uses a resource name for a sensitive preview without mounting its content (truncate=%s)", (truncate) => {
    const memo = create(MemoSchema, {
      name: "memos/example",
      content: "Private content",
      snippet: "Private snippet",
      tags: ["private"],
      attachments: [{ name: "attachments/a", filename: "Private.jpg", type: "image/jpeg" }],
    });
    render(<MemoPreview memo={memo} truncate={truncate} />);
    expect(screen.getByText(memo.name)).toBeVisible();
    expect(screen.queryByText(/Private/)).not.toBeInTheDocument();
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
  });

  it("scopes the sensitive-content overlay to the memo body", () => {
    mockState.blurred = true;
    mockState.memo = createMemo("sensitive content");

    render(<MemoBody compact={false} />);

    const revealButton = screen.getByRole("button", { name: "memo.click-to-show-sensitive-content" });
    const memoBody = revealButton.closest('[data-slot="memo-body"]');

    expect(memoBody).not.toBeNull();
    expect(memoBody).toHaveClass("relative", "w-full");
  });

  it("keeps reactions interactive while sensitive content is blurred", () => {
    mockState.blurred = true;
    mockState.memo = createMemo("sensitive content", [{ reactionType: "👍", creator: "users/alice" }]);

    const { rerender } = render(<MemoBody compact={false} />);
    const reaction = screen.getByRole("button", { name: "memo-reaction" });
    expect(screen.queryByText("sensitive content")).not.toBeInTheDocument();
    expect(screen.queryByTestId("attachment-gallery")).not.toBeInTheDocument();
    expect(screen.queryByTestId("attachment-rows")).not.toBeInTheDocument();
    mockState.showBlurredContent = true;
    rerender(<MemoBody compact={false} />);
    expect(screen.getByText("sensitive content")).toBeVisible();
    expect(screen.getByTestId("attachment-gallery")).toBeVisible();
    expect(screen.getByTestId("attachment-rows")).toBeVisible();
    expect(reaction.closest('[data-slot="memo-body"]')).toBeNull();

    fireEvent.click(reaction);
    expect(mockState.reactionClick).toHaveBeenCalledOnce();
  });
});
