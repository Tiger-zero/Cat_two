import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  listMemos: vi.fn(),
}));

vi.mock("@/connect", () => ({
  memoServiceClient: { listMemos: mocks.listMemos },
}));

vi.mock("@/hooks/useCurrentUser", () => ({
  default: () => ({ name: "users/alice" }),
}));

import { useLinkMemo } from "@/components/MemoEditor/edit/hooks/useLinkMemo";

describe("useLinkMemo search filter", () => {
  beforeEach(() => {
    mocks.listMemos.mockResolvedValue({ memos: [] });
  });

  it.each(["meeting", 'say "hi"', "C:\\"])("sends %j as one literal search term with the owner filter", async (searchText) => {
    const { result } = renderHook(() => useLinkMemo({ isOpen: true, existingRelations: [], onAddRelation: vi.fn() }));

    act(() => {
      result.current.setSearchText(searchText);
    });

    await waitFor(() =>
      expect(mocks.listMemos).toHaveBeenLastCalledWith(
        expect.objectContaining({ filter: 'creator == "users/alice"', search: expect.objectContaining({ keywords: [searchText] }) }),
      ),
    );
  });
});
