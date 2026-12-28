import { Button, Combobox } from "@usememos/ui";
import { HashIcon, XIcon } from "lucide-react";
import { useMemo } from "react";
import { useTagCounts } from "@/hooks/useUserQueries";
import { useTranslate } from "@/utils/i18n";

export function useTagPaths() {
  const { data } = useTagCounts();
  return useMemo(() => Object.keys(data ?? {}).sort((a, b) => a.localeCompare(b)), [data]);
}

interface PathFieldProps {
  label: string;
  tags: string[];
  selected: string[];
  onChange: (tags: string[]) => void;
}

export function TagPathField({ label, tags, selected, onChange }: PathFieldProps) {
  const t = useTranslate();
  return (
    <div className="flex flex-col gap-2">
      <span className="mu-label">{label}</span>
      <Combobox.Root
        items={tags.filter((tag) => !selected.includes(tag))}
        value={null}
        limit={60}
        onValueChange={(tag: string | null) => tag && onChange([...selected, tag])}
      >
        <Combobox.Input icon={<HashIcon />} aria-label={label} triggerLabel={label} placeholder={t("tag-path.choose")} />
        <Combobox.Popup>
          <Combobox.Empty>{t("tag-path.empty")}</Combobox.Empty>
          <Combobox.List aria-label={label}>
            {(tag: string) => (
              <Combobox.Item key={tag} value={tag}>
                <span className="truncate">{tag}</span>
              </Combobox.Item>
            )}
          </Combobox.List>
        </Combobox.Popup>
      </Combobox.Root>
      <SelectedTags selected={selected} onChange={onChange} />
    </div>
  );
}

export function SelectedTags({ selected, onChange }: Pick<PathFieldProps, "selected" | "onChange">) {
  const t = useTranslate();
  if (!selected.length) return null;
  return (
    <div className="flex min-w-0 flex-wrap gap-1">
      {selected.map((tag) => (
        <Button
          key={tag}
          type="button"
          size="sm"
          className="max-w-full"
          iconEnd={<XIcon />}
          aria-label={t("tag-path.remove", { tag })}
          onClick={() => onChange(selected.filter((item) => item !== tag))}
        >
          <span className="truncate">#{tag}</span>
        </Button>
      ))}
    </div>
  );
}
