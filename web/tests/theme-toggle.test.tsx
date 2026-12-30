import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ThemeToggle from "@/components/AppSidebar/ThemeToggle";
import { SettingList } from "@/components/Settings/SettingList";
import ThemePreviewSelector from "@/components/Settings/ThemePreviewSelector";
import { loadTheme } from "@/utils/theme";

const mocks = vi.hoisted(() => ({
  currentUser: undefined as { name: string } | undefined,
  isUserSettingsInitialized: true,
  mutate: vi.fn(),
  refetchSettings: vi.fn(),
}));

vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => mocks }));
vi.mock("@/hooks/useUserQueries", () => ({ useUpdateUserGeneralSetting: () => ({ mutateAsync: mocks.mutate, isPending: false }) }));
vi.mock("@/lib/error", () => ({ handleError: vi.fn() }));
vi.mock("@/utils/i18n", async (original) => ({
  ...(await original<typeof import("@/utils/i18n")>()),
  useTranslate: () => (key: string) => key,
}));

const darkLabel = "setting.preference.theme-dark";
const lightLabel = "setting.preference.theme-light";

describe("quick theme toggle", () => {
  beforeEach(() => {
    mocks.currentUser = undefined;
    mocks.isUserSettingsInitialized = true;
    mocks.mutate.mockReset();
    mocks.refetchSettings.mockReset();
    loadTheme("default");
  });

  it("applies and stores both guest choices and keeps mounted controls in sync", () => {
    render(
      <>
        <ThemeToggle />
        <ThemeToggle />
      </>,
    );

    fireEvent.click(screen.getAllByRole("button", { name: darkLabel })[0]);
    expect(document.documentElement).toHaveAttribute("data-theme", "dark");
    expect(localStorage.getItem("memos-theme")).toBe("default-dark");
    expect(screen.getAllByRole("button", { name: lightLabel })).toHaveLength(2);

    fireEvent.click(screen.getAllByRole("button", { name: lightLabel })[1]);
    expect(document.documentElement).toHaveAttribute("data-theme", "light");
    expect(localStorage.getItem("memos-theme")).toBe("default");
    expect(mocks.mutate).not.toHaveBeenCalled();
  });

  it("still switches when another tab already stored the requested theme", () => {
    render(<ThemeToggle />);
    localStorage.setItem("memos-theme", "default-dark");
    fireEvent.click(screen.getByRole("button", { name: darkLabel }));
    expect(document.documentElement).toHaveAttribute("data-theme", "dark");
    expect(screen.getByRole("button", { name: lightLabel })).toBeInTheDocument();
  });

  it("follows an external theme selection and saves the signed-in preference", async () => {
    mocks.currentUser = { name: "users/alice" };
    render(<ThemeToggle />);
    act(() => loadTheme("default-dark"));

    fireEvent.click(screen.getByRole("button", { name: lightLabel }));
    expect(document.documentElement).toHaveAttribute("data-theme", "light");
    expect(mocks.mutate).toHaveBeenCalledExactlyOnceWith({ generalSetting: { theme: "default" }, updateMask: ["theme"] });
    await waitFor(() => expect(mocks.refetchSettings).toHaveBeenCalledOnce());
  });

  it("keeps one tab stop and applies a theme once per keyboard choice, preserving system", async () => {
    mocks.currentUser = { name: "users/alice" };
    render(
      <SettingList>
        <ThemePreviewSelector />
      </SettingList>,
    );
    const choices = screen.getAllByRole("radio");
    expect(choices).toHaveLength(4);
    const [system, light, dark] = choices;
    expect(light).toBeChecked();
    expect(choices.filter((radio) => radio.tabIndex === 0)).toEqual([light]);
    const changed = vi.fn();
    window.addEventListener("memos:theme-change", changed);
    try {
      act(() => light.focus());
      fireEvent.keyDown(light, { key: "ArrowRight" });
      await waitFor(() => expect(dark).toBeChecked());
      expect(dark).toHaveFocus();
      expect(changed).toHaveBeenCalledOnce();
      fireEvent.click(system);
      expect(system).toBeChecked();
      expect(localStorage.getItem("memos-theme")).toBe("system");
      expect(mocks.mutate).toHaveBeenLastCalledWith({ generalSetting: { theme: "system" }, updateMask: ["theme"] });
      expect(changed).toHaveBeenCalledTimes(2);
    } finally {
      window.removeEventListener("memos:theme-change", changed);
    }
  });

  it("keeps newer choices when earlier saves fail and restores the last saved theme on failure", async () => {
    mocks.currentUser = { name: "users/alice" };
    const first = Promise.withResolvers<void>();
    const second = Promise.withResolvers<void>();
    const third = Promise.withResolvers<void>();
    mocks.mutate.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise).mockReturnValueOnce(third.promise);
    render(
      <>
        <ThemeToggle />
        <SettingList>
          <ThemePreviewSelector />
        </SettingList>
      </>,
    );

    fireEvent.click(screen.getByRole("button", { name: darkLabel }));
    fireEvent.click(screen.getByRole("radio", { name: "setting.preference.theme-paper" }));
    fireEvent.click(screen.getByRole("radio", { name: darkLabel }));
    await act(async () => first.reject(new Error("old failure")));
    expect(localStorage.getItem("memos-theme")).toBe("default-dark");
    await act(async () => second.resolve());
    expect(mocks.refetchSettings).not.toHaveBeenCalled();
    await act(async () => third.reject(new Error("latest failure")));
    expect(localStorage.getItem("memos-theme")).toBe("paper");
    expect(document.documentElement).toHaveAttribute("data-theme", "paper");
    expect(screen.getByRole("radio", { name: "setting.preference.theme-paper" })).toBeChecked();
  });

  it("respects another tab's newer selection if saving in this one fails", async () => {
    mocks.currentUser = { name: "users/alice" };
    const save = Promise.withResolvers<void>();
    mocks.mutate.mockReturnValueOnce(save.promise);
    render(<ThemeToggle />);
    fireEvent.click(screen.getByRole("button", { name: darkLabel }));
    localStorage.setItem("memos-theme", "paper");
    await act(async () => save.reject(new Error("offline")));
    expect(document.documentElement).toHaveAttribute("data-theme", "paper");
    expect(localStorage.getItem("memos-theme")).toBe("paper");
  });

  it("switches in the current session when storage is unavailable", () => {
    const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("storage disabled");
    });
    try {
      render(<ThemeToggle />);
      fireEvent.click(screen.getByRole("button", { name: darkLabel }));
      expect(document.documentElement).toHaveAttribute("data-theme", "dark");
      expect(screen.getByRole("button", { name: lightLabel })).toBeInTheDocument();
    } finally {
      setItem.mockRestore();
      act(() => loadTheme("default"));
    }
  });
});
