import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import RelatedMemosDialog from "@/components/RelatedMemosDialog";
import { dailyReviewKey } from "@/hooks/useDailyReview";
import { updateDevicePreferences } from "@/hooks/useDevicePreferences";
import { RelatedMemo_Reason, RelatedMemoSchema } from "@/types/proto/api/memo_service_pb";

const list = vi.hoisted(() => vi.fn());
vi.mock("@/connect", () => ({ memoServiceClient: { listRelatedMemos: list } }));

const match = create(RelatedMemoSchema, {
  name: "memos/match",
  snippet: "![text](https://example.invalid/img.png) #inline",
  reason: RelatedMemo_Reason.REFERENCE,
  sharedTags: ["work/leaf", "inline"],
  createTime: timestampFromDate(new Date("2026-11-19T16:30:00Z")),
});

function Destination() {
  return <span>{useLocation().state.from}</span>;
}

function mount(fromReview = false) {
  const client = new QueryClient();
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/memos/origin"]}>
        <Routes>
          <Route
            path="/memos/origin"
            element={<RelatedMemosDialog memo={{ name: "memos/origin", creator: "users/sample" }} fromReview={fromReview} />}
          />
          <Route path="/memos/match" element={<Destination />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return client;
}

const trigger = () => screen.getByRole("button", { name: "Find related" });
beforeEach(() => {
  localStorage.clear();
  list.mockReset().mockResolvedValue({ memos: [match] });
});

describe("related memos", () => {
  it("only requests on open, renders plain text and sends the exact source to the detail route", async () => {
    mount();
    expect(list).not.toHaveBeenCalled();
    fireEvent.click(trigger());
    const link = await screen.findByRole("link");
    expect(link).toHaveTextContent("Reference");
    expect(link).toHaveTextContent("2026-11-20 00:30");
    expect(link).toHaveTextContent("#work/leaf");
    expect(link).toHaveTextContent(match.snippet);
    expect(link.textContent?.match(/#inline/g)).toHaveLength(1);
    expect(document.querySelector("img")).toBeNull();
    expect(list).toHaveBeenCalledWith({ parent: "memos/origin", hideSharedTags: false }, { signal: expect.anything() });
    fireEvent.click(link);
    expect(await screen.findByText("/memos/origin")).toBeVisible();
  });

  it("leaves review in place and drops shared candidates before the filtered result arrives", async () => {
    mount(true);
    fireEvent.click(trigger());
    expect(await screen.findByRole("link")).toHaveAttribute("target", "_blank");
    list.mockResolvedValueOnce({ memos: [] });
    fireEvent.click(screen.getByRole("switch", { name: "Hide shared tags" }));
    expect(screen.queryByText(match.snippet)).toBeNull();
    expect(await screen.findByText("No other references or annotations.")).toBeVisible();
    expect(list).toHaveBeenLastCalledWith({ parent: "memos/origin", hideSharedTags: true }, { signal: expect.anything() });
    fireEvent.click(screen.getByRole("button", { name: "Back to original" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(trigger()).toBeVisible();
  });

  it("clears previews on a privacy reset, including a failed recheck", async () => {
    const client = mount();
    fireEvent.click(trigger());
    await screen.findByText(match.snippet);
    let reject!: (error: Error) => void;
    list.mockImplementationOnce(
      () =>
        new Promise((_, fail) => {
          reject = fail;
        }),
    );
    act(() => {
      void client.resetQueries({ queryKey: dailyReviewKey });
    });
    await waitFor(() => expect(screen.queryByText(match.snippet)).toBeNull());
    act(() => reject(new Error("source unavailable")));
    await screen.findByRole("alert");
    expect(screen.queryByText(match.snippet)).toBeNull();
    list.mockResolvedValueOnce({ memos: [] });
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("No related memos yet.")).toBeVisible();
  });

  it("hides the entry independently of version history", () => {
    updateDevicePreferences({ relatedMemos: false, memoHistory: true });
    mount();
    expect(screen.queryByRole("button", { name: "Find related" })).toBeNull();
    expect(list).not.toHaveBeenCalled();
  });
});
