import { Select, Switch } from "@usememos/ui";
import { DEFAULT_MEMO_FONT_SIZE, MEMO_FONT_SIZES, updateDevicePreferences, useDevicePreferences } from "@/hooks/useDevicePreferences";
import { useSourceMode } from "@/hooks/useSourceMode";
import { useTranslate } from "@/utils/i18n";
import SettingGroup from "./SettingGroup";
import { SettingList, SettingListItem } from "./SettingList";
import SettingSection from "./SettingSection";

const EditorSection = () => {
  const t = useTranslate();
  const [editorMode, setEditorMode] = useSourceMode();
  const { fontSize } = useDevicePreferences();
  const sizes = MEMO_FONT_SIZES.map((value) => ({
    value,
    label: value === DEFAULT_MEMO_FONT_SIZE ? t("setting.editor.default-font-size", { size: value }) : `${value} px`,
  }));

  return (
    <SettingSection title={t("setting.editor.label")}>
      <SettingList aria-label={t("setting.editor.label")}>
        <SettingListItem label={t("editor.markdown-mode")} description={t("setting.editor.markdown-mode-description")}>
          <Switch
            aria-label={t("editor.markdown-mode")}
            checked={editorMode === "source"}
            onCheckedChange={(checked) => setEditorMode(checked ? "source" : "rich")}
          />
        </SettingListItem>
      </SettingList>

      <SettingGroup title={t("setting.preference.appearance-title")}>
        <SettingList>
          <SettingListItem
            label={t("setting.editor.font-size")}
            description={<span className="memo-text">{t("setting.editor.font-size-description")}</span>}
          >
            <Select.Root
              value={fontSize}
              items={sizes}
              onValueChange={(value) => value !== null && updateDevicePreferences({ fontSize: value })}
            >
              <Select.Trigger className="min-w-32 tabular-nums">
                <Select.Value />
              </Select.Trigger>
              <Select.Popup>
                {sizes.map(({ value, label }) => (
                  <Select.Item key={value} value={value}>
                    {label}
                  </Select.Item>
                ))}
              </Select.Popup>
            </Select.Root>
          </SettingListItem>
        </SettingList>
      </SettingGroup>
    </SettingSection>
  );
};

export default EditorSection;
