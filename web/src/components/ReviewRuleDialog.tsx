import { Code } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Checkbox, Combobox, Dialog, Select, Spinner, Toggle, ToggleGroup } from "@usememos/ui";
import { isEqual } from "lodash-es";
import { HashIcon, SlidersHorizontalIcon, XIcon } from "lucide-react";
import { useState } from "react";
import { reviewServiceClient } from "@/connect";
import { dailyReviewKey } from "@/hooks/useDailyReview";
import { useTagCounts } from "@/hooks/useUserQueries";
import { hasConnectCode } from "@/lib/error";
import { toast } from "@/lib/toast";
import type { ReviewRule, ReviewSettings } from "@/types/proto/api/review_service_pb";
import { useTranslate } from "@/utils/i18n";

interface PathFieldProps {
  label: string;
  tags: string[];
  selected: string[];
  onChange: (tags: string[]) => void;
}

function PathField({ label, tags, selected, onChange }: PathFieldProps) {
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
        <Combobox.Input icon={<HashIcon />} aria-label={label} triggerLabel={label} placeholder={t("review-rule.choose")} />
        <Combobox.Popup>
          <Combobox.Empty>{t("review-rule.empty")}</Combobox.Empty>
          <Combobox.List aria-label={label}>
            {(tag: string) => (
              <Combobox.Item key={tag} value={tag}>
                <span className="truncate">{tag}</span>
              </Combobox.Item>
            )}
          </Combobox.List>
        </Combobox.Popup>
      </Combobox.Root>
      {selected.length > 0 && (
        <div className="flex flex-wrap gap-1">
          {selected.map((tag) => (
            <Button
              key={tag}
              size="sm"
              className="max-w-full"
              iconEnd={<XIcon />}
              aria-label={t("review-rule.remove", { tag })}
              onClick={() => onChange(selected.filter((item) => item !== tag))}
            >
              <span className="truncate">#{tag}</span>
            </Button>
          ))}
        </div>
      )}
    </div>
  );
}

function RulesForm({
  settings,
  current,
  close,
  reload,
}: {
  settings: ReviewSettings;
  current: ReviewRule;
  close: () => void;
  reload: () => void;
}) {
  const t = useTranslate();
  const client = useQueryClient();
  const { data } = useTagCounts();
  const tags = Object.keys(data ?? {}).sort((a, b) => a.localeCompare(b));
  const initial = settings.pending ?? current;
  const [rule, setRule] = useState(initial);
  const [never, setNever] = useState(settings.never);
  const periods = [0, 1, 3, 6, 12].map((value) => ({
    value,
    label: value ? t("review-rule.months", { count: value }) : t("review-rule.all"),
  }));
  const save = useMutation({
    mutationFn: () => reviewServiceClient.saveReviewRule({ expectedVersion: settings.version, rule, never }),
    retry: false,
    networkMode: "always",
    onSuccess(result) {
      void client.resetQueries({ queryKey: dailyReviewKey });
      toast.add({
        title: result.pending ? t("review-rule.deferred", { date: result.pendingDay }) : t("review-rule.saved"),
        type: "success",
      });
      close();
    },
  });
  const conflict = hasConnectCode(save.error, Code.Aborted);
  const restoring = !!settings.pending && isEqual(rule, current);
  const unchanged = !settings.needsReview && isEqual(rule, initial) && isEqual(never, settings.never);
  return (
    <>
      {settings.needsReview && (
        <p role="alert" className="mu-body text-mu-danger">
          {t("review-rule.needs-review")}
        </p>
      )}
      {settings.pending && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-mu-md bg-mu-well p-2 mu-caption">
          {restoring ? t("review-rule.restoring") : t("review-rule.pending", { date: settings.pendingDay })}
          <Button size="sm" onClick={() => setRule(current)} disabled={restoring || save.isPending}>
            {t("review-rule.restore")}
          </Button>
        </div>
      )}
      <fieldset disabled={save.isPending} className="min-w-0 space-y-5">
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-2">
            <div className="mu-label">{t("review-rule.count")}</div>
            <ToggleGroup
              fullWidth
              aria-label={t("review-rule.count")}
              value={[String(rule.count)]}
              onValueChange={([value]) => value && setRule({ ...rule, count: Number(value) })}
            >
              {[4, 8, 12].map((n) => (
                <Toggle key={n} value={String(n)}>
                  {n}
                </Toggle>
              ))}
            </ToggleGroup>
          </div>
          <div className="space-y-2">
            <div className="mu-label">{t("review-rule.period")}</div>
            <Select.Root items={periods} value={rule.months} onValueChange={(months) => months !== null && setRule({ ...rule, months })}>
              <Select.Trigger className="w-full" aria-label={t("review-rule.period")}>
                <Select.Value />
              </Select.Trigger>
              <Select.Popup>
                {periods.map(({ value, label }) => (
                  <Select.Item key={value} value={value}>
                    {label}
                  </Select.Item>
                ))}
              </Select.Popup>
            </Select.Root>
          </div>
        </div>
        <div className="space-y-3 border-t border-mu-line pt-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="mu-label">{t("review-rule.tags")}</h3>
            <label className="flex items-center gap-2 mu-body">
              <Checkbox checked={rule.untagged} onCheckedChange={(untagged) => setRule({ ...rule, untagged, include: [] })} />
              {t("review-rule.untagged")}
            </label>
          </div>
          {!rule.untagged && (
            <>
              <p className="mu-caption text-mu-text-secondary">{t("review-rule.match")}</p>
              <div className="grid gap-4 sm:grid-cols-2">
                <PathField
                  label={t("review-rule.include")}
                  tags={tags}
                  selected={rule.include}
                  onChange={(include) => setRule({ ...rule, include })}
                />
                <PathField
                  label={t("review-rule.exclude")}
                  tags={tags}
                  selected={rule.exclude}
                  onChange={(exclude) => setRule({ ...rule, exclude })}
                />
              </div>
            </>
          )}
        </div>
        <div className="space-y-2 border-t border-mu-line pt-4">
          <PathField label={t("review-rule.never")} tags={tags} selected={never} onChange={setNever} />
          <p className="mu-caption text-mu-text-secondary">{t("review-rule.immediate")}</p>
        </div>
      </fieldset>
      {save.isError && (
        <div role="alert" className="flex flex-wrap items-center gap-2 mu-body">
          {conflict ? t("review-rule.conflict") : t("review-rule.error")}
          {conflict && (
            <Button size="sm" onClick={reload}>
              {t("review-rule.reload")}
            </Button>
          )}
        </div>
      )}
      <Dialog.Footer>
        <Dialog.Close render={<Button disabled={save.isPending}>{t("common.cancel")}</Button>} />
        <Button variant="primary" disabled={save.isPending || unchanged || conflict} onClick={() => save.mutate()}>
          {t("common.save")}
        </Button>
      </Dialog.Footer>
    </>
  );
}

function RuleContent({ close }: { close: () => void }) {
  const t = useTranslate();
  const query = useQuery({
    queryKey: ["review-settings"],
    queryFn: ({ signal }) => reviewServiceClient.getReviewRule({}, { signal }),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  if (query.isFetching) return <Spinner />;
  if (!query.data?.current || query.isError)
    return (
      <div role="alert" className="flex items-center justify-between gap-2">
        {t("review-rule.error")}
        <Button onClick={() => query.refetch()}>{t("common.retry")}</Button>
      </div>
    );
  return (
    <RulesForm
      key={query.data.version.toString()}
      settings={query.data}
      current={query.data.current}
      close={close}
      reload={query.refetch}
    />
  );
}

export default function ReviewRuleDialog() {
  const t = useTranslate();
  const [open, setOpen] = useState(false);
  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger
        render={
          <Button variant="ghost" size="sm" icon={<SlidersHorizontalIcon />}>
            {t("review-rule.title")}
          </Button>
        }
      />
      <Dialog.Popup closeLabel={t("common.close")} style={{ "--mu-dialog-width": "34rem" } as React.CSSProperties}>
        <Dialog.Title>{t("review-rule.title")}</Dialog.Title>
        <Dialog.Description>{t("review-rule.schedule")}</Dialog.Description>
        {open && <RuleContent close={() => setOpen(false)} />}
      </Dialog.Popup>
    </Dialog.Root>
  );
}
