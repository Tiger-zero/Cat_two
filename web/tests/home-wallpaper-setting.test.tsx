import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import HomeWallpaperSetting from "@/components/Settings/HomeWallpaperSetting";
import { SettingList } from "@/components/Settings/SettingList";
import { HOME_WALLPAPER_ACCEPT, MAX_HOME_WALLPAPER_BYTES, useHomeWallpaper } from "@/hooks/useHomeWallpaper";

vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key.split(".").at(-1) }));
vi.mock("@/hooks/useHomeWallpaper", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/hooks/useHomeWallpaper")>()),
  useHomeWallpaper: vi.fn(),
}));

const initial = { imageUrl: "/private/image" as string | null, opacity: 45, error: null as Error | null };
const actions = { refetch: vi.fn(), setImage: vi.fn(), reset: vi.fn(), setOpacity: vi.fn() };
function useWallpaperFixture() {
  const [imageUrl, setUrl] = useState<string | null>(initial.imageUrl);
  const [opacity, saveOpacity] = useState(initial.opacity);
  return {
    imageUrl,
    opacity,
    error: initial.error,
    isLoading: false,
    isPending: false,
    refetch: actions.refetch,
    setImage: async (file: File) => {
      await actions.setImage(file);
      setUrl("/private/new");
    },
    setOpacity: async (value: number) => {
      await actions.setOpacity(value);
      saveOpacity(value);
    },
    reset: async () => {
      await actions.reset();
      setUrl(null);
      saveOpacity(45);
    },
  };
}
function renderSetting() {
  const result = render(
    <SettingList>
      <HomeWallpaperSetting />
    </SettingList>,
  );
  return result.container.querySelector<HTMLInputElement>('input[type="file"]')!;
}
function previewImages() {
  return ["light-preview", "dark-preview"].map((label) =>
    within(screen.getByRole("figure", { name: label })).queryByRole("presentation", { hidden: true }),
  );
}

describe("Home wallpaper settings", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    initial.error = null;
    initial.imageUrl = "/private/image";
    vi.mocked(useHomeWallpaper).mockImplementation(useWallpaperFixture);
  });

  it("previews every input in both themes and saves the opacity once on commit, including the endpoints", async () => {
    renderSetting();
    const slider = screen.getByRole("slider", { name: "opacity" });
    expect(slider).toHaveValue("45");
    expect(slider).toHaveAttribute("aria-valuetext", "45%");
    for (const img of previewImages()) expect(img).toHaveStyle({ opacity: 0.45 });

    fireEvent.input(slider, { target: { value: "23" } });
    fireEvent.input(slider, { target: { value: "0" } });
    for (const img of previewImages()) expect(img).toHaveStyle({ opacity: 0 });
    expect(actions.setOpacity).not.toHaveBeenCalled();
    fireEvent.change(slider, { target: { value: "0" } });
    await waitFor(() => expect(actions.setOpacity).toHaveBeenCalledExactlyOnceWith(0));
    fireEvent.change(slider, { target: { value: "100" } });
    await waitFor(() => expect(slider).toHaveAttribute("aria-valuetext", "100%"));
    expect(actions.setOpacity).toHaveBeenLastCalledWith(100);
    for (const img of previewImages()) expect(img).toHaveStyle({ opacity: 1 });
  });

  it("restores the default, then lets the user upload or replace an image through the picker", async () => {
    const input = renderSetting();
    expect(input.accept).toBe(HOME_WALLPAPER_ACCEPT);
    fireEvent.click(screen.getByRole("button", { name: "reset" }));
    const upload = await screen.findByRole("button", { name: "upload" });
    expect(actions.reset).toHaveBeenCalledOnce();
    expect(screen.queryByRole("slider")).not.toBeInTheDocument();
    expect(screen.queryByRole("figure")).not.toBeInTheDocument();
    const openPicker = vi.spyOn(input, "click");
    fireEvent.click(upload);
    expect(openPicker).toHaveBeenCalledOnce();

    const file = new File(["image data"], "wall.png", { type: "image/png" });
    fireEvent.change(input, { target: { files: [file] } });
    await screen.findByRole("button", { name: "replace" });
    expect(actions.setImage).toHaveBeenCalledExactlyOnceWith(file);
    expect(input.value).toBe("");
    const slider = screen.getByRole("slider");
    expect(slider).toHaveValue("45");
    fireEvent.change(slider, { target: { value: "46" } });
    await waitFor(() => expect(actions.setOpacity).toHaveBeenCalledExactlyOnceWith(46));
    for (const img of previewImages()) expect(img).toHaveAttribute("src", "/private/new");
  });

  it("shows only the upload action until the first image and commits the newly mounted slider", async () => {
    initial.imageUrl = null;
    const input = renderSetting();
    expect(screen.getByText("formats")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "reset" })).not.toBeInTheDocument();
    expect(screen.queryByRole("slider")).not.toBeInTheDocument();
    expect(screen.queryByRole("figure")).not.toBeInTheDocument();

    fireEvent.change(input, { target: { files: [new File(["test"], "photo.webp", { type: "image/webp" })] } });
    const slider = await screen.findByRole("slider");
    expect(slider).toHaveValue("45");
    fireEvent.input(slider, { target: { value: "46" } });
    fireEvent.change(slider);
    await waitFor(() => expect(actions.setOpacity).toHaveBeenCalledExactlyOnceWith(46));
    fireEvent.click(screen.getByRole("button", { name: "reset" }));
    await screen.findByRole("button", { name: "upload" });
    fireEvent.change(slider, { target: { value: "80" } });
    expect(actions.setOpacity).toHaveBeenCalledOnce();
  });

  it("reports invalid or oversized images and keeps the existing wallpaper on a failed replacement", async () => {
    const input = renderSetting();
    const unsupported = new File(["test"], "note.txt", { type: "text/plain" });
    const oversized = new File(["test"], "photo.webp", { type: "image/webp" });
    Object.defineProperty(oversized, "size", { value: MAX_HOME_WALLPAPER_BYTES + 1 });
    for (const file of [unsupported, oversized]) {
      fireEvent.change(input, { target: { files: [file] } });
      expect(screen.getByRole("alert")).toHaveTextContent("invalid-file");
    }
    expect(actions.setImage).not.toHaveBeenCalled();

    actions.setImage.mockRejectedValue(new Error("upload failed"));
    fireEvent.change(input, { target: { files: [new File(["test"], "valid.jpg", { type: "image/jpeg" })] } });
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("save-error"));
    for (const img of previewImages()) expect(img).toHaveAttribute("src", initial.imageUrl);
  });

  it("reverts an unsaved opacity and provides a retry button for load errors", async () => {
    actions.setOpacity.mockRejectedValue(new Error("save failed"));
    const { unmount } = render(
      <SettingList>
        <HomeWallpaperSetting />
      </SettingList>,
    );
    fireEvent.change(screen.getByRole("slider"), { target: { value: "80" } });
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("save-error"));
    expect(screen.getByRole("slider")).toHaveValue("45");

    unmount();
    initial.error = new Error("load failed");
    renderSetting();
    expect(screen.getByRole("alert")).toHaveTextContent("load-error");
    fireEvent.click(screen.getByRole("button", { name: "retry" }));
    expect(actions.refetch).toHaveBeenCalledOnce();
  });
});
