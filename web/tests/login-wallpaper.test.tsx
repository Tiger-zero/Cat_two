import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useLoginWallpaper } from "@/hooks/useLoginWallpaper";

const eightHours = 8 * 60 * 60 * 1000;
const request = vi.fn<typeof fetch>();
const decode = vi.fn<() => Promise<void>>();
const manifest = (id: string) => ({
  imageUrl: `/auth/wallpaper/image?v=${id}`,
  title: id,
  copyright: `© ${id}`,
  nextRefreshAt: new Date(Date.now() + eightHours).toISOString(),
});

beforeEach(() => {
  vi.useFakeTimers();
  request.mockReset();
  decode.mockReset().mockResolvedValue(undefined);
  vi.stubGlobal("fetch", request);
  vi.stubGlobal(
    "Image",
    class {
      src = "";
      decode = decode;
    },
  );
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("sign-in wallpaper", () => {
  it("rotates an open page at the server deadline, with the matching credit", async () => {
    const first = manifest("one");
    request.mockResolvedValueOnce(Response.json(first)).mockImplementationOnce(async () => Response.json(manifest("two")));
    const { result } = renderHook(() => useLoginWallpaper(true));
    await act(async () => {});
    expect(result.current).toEqual(first);
    await act(() => vi.advanceTimersByTimeAsync(eightHours - 1));
    expect(request).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(result.current?.copyright).toBe("© two");
  });

  it("recovers from an initial outage and keeps the last decoded image during a failed rotation", async () => {
    request.mockRejectedValueOnce(new Error("offline")).mockImplementation(async () => Response.json(manifest("one")));
    const { result } = renderHook(() => useLoginWallpaper(true));
    await act(async () => {});
    expect(result.current).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(result.current?.title).toBe("one");
    request.mockImplementation(async () => Response.json(manifest("two")));
    decode.mockRejectedValueOnce(new Error("image unavailable"));
    await act(() => vi.advanceTimersByTimeAsync(eightHours));
    expect(result.current?.title).toBe("one");
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(result.current?.title).toBe("two");
  });

  it("stops fetching when disabled and clears an unavailable or disabled wallpaper", async () => {
    request.mockResolvedValueOnce(Response.json(manifest("one"))).mockResolvedValueOnce(new Response(null, { status: 404 }));
    const { result, rerender } = renderHook(({ enabled }) => useLoginWallpaper(enabled), { initialProps: { enabled: false } });
    expect(request).not.toHaveBeenCalled();
    rerender({ enabled: true });
    await act(async () => {});
    expect(result.current?.title).toBe("one");
    await act(() => vi.advanceTimersByTimeAsync(eightHours));
    expect(result.current).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(eightHours));
    expect(request).toHaveBeenCalledTimes(2);
    rerender({ enabled: false });
    await act(() => vi.advanceTimersByTimeAsync(eightHours));
    expect(request).toHaveBeenCalledTimes(2);
  });
});
