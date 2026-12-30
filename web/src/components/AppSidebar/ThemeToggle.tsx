import { Button, Tooltip } from "@usememos/ui";
import { MoonIcon, SunIcon } from "lucide-react";
import { useResolvedTheme } from "@/hooks/useResolvedTheme";
import { useChangeTheme } from "@/hooks/useUserTheme";
import { useTranslate } from "@/utils/i18n";
import { isDarkTheme } from "@/utils/theme";

const ThemeToggle = () => {
  const t = useTranslate();
  const { changeTheme, isPending, ready } = useChangeTheme();
  const dark = isDarkTheme(useResolvedTheme());
  const nextTheme = dark ? "default" : "default-dark";
  const label = t(dark ? "setting.preference.theme-light" : "setting.preference.theme-dark");

  return (
    <Tooltip.Root>
      <Tooltip.Trigger
        render={
          <Button
            variant="ghost"
            icon={dark ? <SunIcon /> : <MoonIcon />}
            aria-label={label}
            disabled={isPending || !ready}
            onClick={() => void changeTheme(nextTheme)}
          />
        }
      />
      <Tooltip.Popup side="bottom">{label}</Tooltip.Popup>
    </Tooltip.Root>
  );
};

export default ThemeToggle;
