import { Radio } from "@base-ui/react/radio";
import { List, RadioGroup } from "@usememos/ui";
import { CheckIcon } from "lucide-react";
import { useId } from "react";
import { useThemePreference } from "@/hooks/useResolvedTheme";
import { useChangeTheme } from "@/hooks/useUserTheme";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";
import { THEME_OPTIONS } from "@/utils/theme";
import HomePreview from "./HomePreview";

export default function ThemePreviewSelector() {
  const t = useTranslate();
  const theme = useThemePreference();
  const { changeTheme, ready } = useChangeTheme();
  const descriptionId = useId();

  return (
    <List.Item className="@container">
      <div className="mb-3 flex flex-wrap items-center gap-x-2.5">
        <span className="mu-label">{t("setting.preference.theme")}</span>
        <span id={descriptionId} className="mu-caption text-mu-text-secondary">
          {t("setting.preference.theme-description")}
        </span>
      </div>
      <RadioGroup
        aria-label={t("setting.preference.theme")}
        aria-describedby={descriptionId}
        orientation="horizontal"
        disabled={!ready}
        value={theme}
        onValueChange={changeTheme}
        className="grid grid-cols-2 gap-3 @min-[560px]:grid-cols-4 @min-[560px]:gap-4"
      >
        {THEME_OPTIONS.map(({ value, labelKey }) => (
          <Radio.Root
            key={value}
            value={value}
            className="group mu-focus flex min-w-0 cursor-pointer flex-col gap-2 rounded-lg border border-transparent text-center mu-caption text-mu-text-secondary data-checked:font-semibold data-checked:text-mu-primary"
          >
            <span
              className={cn(
                "relative aspect-[166/86] overflow-hidden rounded-lg border border-mu-line group-hover:border-mu-control-edge",
                theme === value && "border-(--memos-control-fill) outline outline-(--memos-control-fill)",
              )}
            >
              <HomePreview theme={value === "default-dark" ? "dark" : value === "paper" ? "paper" : "light"} />
              {value === "system" && <HomePreview theme="dark" split />}
              <Radio.Indicator className="absolute end-1.5 top-1.5 grid size-[18px] place-items-center rounded-full bg-(--memos-control-fill) text-mu-on-primary">
                <CheckIcon className="mu-icon-sm" aria-hidden="true" />
              </Radio.Indicator>
            </span>
            {t(labelKey)}
          </Radio.Root>
        ))}
      </RadioGroup>
    </List.Item>
  );
}
