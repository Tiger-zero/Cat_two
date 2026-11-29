import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, it, vi } from "vitest";
import { authenticatedFetch } from "@/connect";
import { useHomeWallpaper } from "@/hooks/useHomeWallpaper";

vi.mock("@/connect", () => ({ authenticatedFetch: vi.fn() }));
const identity: { currentUser?: { name: string } } = {};
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => identity }));

it("shares successful edits, preserves the image after a failure and isolates the next account", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  const request = vi.mocked(authenticatedFetch);
  const read = (version: string, opacity = 45) => Response.json({ version, opacity });
  identity.currentUser = { name: "users/first" };
  request.mockReset().mockResolvedValueOnce(read("original"));
  const { result, rerender } = renderHook(({ enabled }) => ({ home: useHomeWallpaper(enabled), settings: useHomeWallpaper(enabled) }), {
    initialProps: { enabled: false },
    wrapper,
  });
  expect(request).not.toHaveBeenCalled();
  rerender({ enabled: true });
  await waitFor(() => expect(result.current.home.imageUrl).toBe("/file/users/first/wallpaper?v=original"));
  expect(request).toHaveBeenCalledTimes(1);

  const file = new File(["wallpaper"], "private.png", { type: "image/png" });
  request.mockResolvedValueOnce(read("next"));
  await act(() => result.current.settings.setImage(file));
  await waitFor(() => expect(result.current.home.imageUrl).toBe("/file/users/first/wallpaper?v=next"));
  request.mockResolvedValueOnce(new Response(null, { status: 400 }));
  await act(() => expect(result.current.settings.setImage(file)).rejects.toThrow("400"));
  expect(result.current.home.imageUrl).toBe("/file/users/first/wallpaper?v=next");

  request.mockResolvedValueOnce(read("next", 0));
  await act(() => result.current.settings.setOpacity(0));
  await waitFor(() => expect(result.current.home.opacity).toBe(0));
  request.mockResolvedValueOnce(read(""));
  await act(() => result.current.settings.reset());
  await waitFor(() => expect(result.current.home.imageUrl).toBeNull());
  expect(result.current.home.opacity).toBe(45);

  identity.currentUser = { name: "users/second" };
  request.mockResolvedValueOnce(read("another", 100));
  rerender({ enabled: true });
  await waitFor(() => expect(result.current.home.imageUrl).toBe("/file/users/second/wallpaper?v=another"));
  expect(result.current.home.opacity).toBe(100);
  identity.currentUser = undefined;
  rerender({ enabled: true });
  expect(result.current.home.imageUrl).toBeNull();
  expect(request).toHaveBeenCalledTimes(6);
});
