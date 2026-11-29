import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { accessSessionID, getAccessSessionToken } from "@/auth-state";
import { authenticatedFetch } from "@/connect";
import useCurrentUser from "@/hooks/useCurrentUser";

export const HOME_WALLPAPER_ACCEPT = "image/jpeg,image/png,image/webp";
export const MAX_HOME_WALLPAPER_BYTES = 10 * 1024 * 1024;
export const DEFAULT_HOME_WALLPAPER_OPACITY = 45;

interface Wallpaper {
  version: string;
  opacity: number;
}

async function requestWallpaper(init: RequestInit, session: string) {
  const response = await authenticatedFetch("/internal/home-wallpaper", { cache: "no-store", ...init }, session);
  if (!response.ok) throw new Error(`Home wallpaper request returned HTTP ${response.status}`);
  return (await response.json()) as Wallpaper;
}

export function useHomeWallpaper(enabled = true) {
  const account = useCurrentUser()?.name;
  const session = accessSessionID(getAccessSessionToken());
  const client = useQueryClient();
  const queryKey = ["home-wallpaper", account] as const;
  const active = enabled && Boolean(account);
  const query = useQuery({
    queryKey,
    enabled: active,
    queryFn: ({ signal }) => requestWallpaper({ signal }, session),
    retry: false,
  });
  const mutation = useMutation({
    scope: { id: `home-wallpaper:${account}` },
    mutationFn: ({ init, session }: { init: RequestInit; account: string; session: string }) => requestWallpaper(init, session),
    onMutate: ({ account }) => client.cancelQueries({ queryKey: ["home-wallpaper", account], exact: true }),
    onSuccess: async (data, { account }) => {
      const key = ["home-wallpaper", account];
      await client.cancelQueries({ queryKey: key, exact: true });
      client.setQueryData(key, data);
    },
  });

  async function save(init: RequestInit): Promise<void> {
    if (!active || !account) throw new Error("An active account is required to configure the home wallpaper");
    await mutation.mutateAsync({ init, account, session });
  }

  return {
    imageUrl: active && query.data?.version ? `/file/${account}/wallpaper?v=${encodeURIComponent(query.data.version)}` : null,
    opacity: query.data?.opacity ?? DEFAULT_HOME_WALLPAPER_OPACITY,
    isLoading: query.isLoading,
    isPending: mutation.isPending,
    error: query.error,
    refetch: query.refetch,
    setImage: (file: File) => save({ method: "PUT", body: file }),
    setOpacity: (opacity: number) =>
      save({ method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ opacity }) }),
    reset: () => save({ method: "DELETE" }),
  };
}
