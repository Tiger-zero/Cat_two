import { Button, List } from "@usememos/ui";
import { ImageIcon } from "lucide-react";
import { useEffect, useEffectEvent, useId, useRef, useState } from "react";
import { HOME_WALLPAPER_ACCEPT, MAX_HOME_WALLPAPER_BYTES, useHomeWallpaper } from "@/hooks/useHomeWallpaper";
import { type Translations, useTranslate } from "@/utils/i18n";

interface PreviewProps {
  theme: "light" | "dark";
  label: string;
  imageUrl: string | null;
  opacity: number;
}

function WallpaperPreview({ theme, label, imageUrl, opacity }: PreviewProps) {
  return (
    <figure aria-label={label} className="m-0 min-w-0">
      <div
        data-theme={theme}
        aria-hidden="true"
        className="relative isolate aspect-[2.25] overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas"
      >
        {imageUrl && <img src={imageUrl} alt="" className="absolute inset-0 size-full object-cover" style={{ opacity: opacity / 100 }} />}
        <div className="absolute inset-y-[6%] inset-x-[12%] grid grid-cols-[30%_1fr] gap-[5%]">
          <div className="flex flex-col gap-[7%] rounded-sm bg-mu-canvas/87 p-[9%]">
            <div className="flex items-center gap-1">
              <span className="size-1.5 rounded-full bg-mu-primary" />
              <span className="h-0.5 w-2/5 rounded-full bg-mu-text/70" />
            </div>
            <span className="mt-[8%] h-1 w-3/4 rounded-sm bg-mu-text/25" />
            <div className="grid h-[28%] w-full grid-cols-7 grid-rows-4 gap-px rounded-sm bg-mu-canvas p-px">
              {Array.from({ length: 28 }, (_, day) => (
                <span key={day} className={day >= 18 && day <= 21 ? "rounded-[1px] bg-mu-primary/45" : "rounded-[1px] bg-mu-text/10"} />
              ))}
            </div>
            <span className="h-0.5 w-3/5 rounded-full bg-mu-text/45" />
            <span className="h-0.5 w-2/5 rounded-full bg-mu-text/45" />
          </div>
          <div className="grid min-h-0 grid-rows-[1fr_4fr_5fr_4fr] gap-[5%]">
            <span className="h-0.5 w-1/4 self-center rounded-full bg-mu-text/70" />
            <div className="flex items-end rounded-sm border border-mu-line bg-mu-canvas p-[4%]">
              <span className="h-0.5 w-1/3 rounded-full bg-mu-text/35" />
            </div>
            {[0, 1].map((row) => (
              <div key={row} className="flex flex-col justify-evenly rounded-sm border border-home-note-edge bg-mu-canvas px-[5%]">
                <span className="h-0.5 w-1/3 rounded-full bg-mu-text/65" />
                <span className="h-0.5 w-3/4 rounded-full bg-mu-text/35" />
                <span className="h-0.5 w-1/5 rounded-sm bg-mu-accent/60" />
              </div>
            ))}
          </div>
        </div>
      </div>
      <figcaption className="mt-1 mu-caption text-mu-text-secondary">{label}</figcaption>
    </figure>
  );
}

export default function HomeWallpaperSetting() {
  const t = useTranslate();
  const { imageUrl, opacity, setImage, setOpacity, reset, isLoading, isPending, error, refetch } = useHomeWallpaper();
  const [operationError, setOperationError] = useState<Translations>();
  const [changingImage, setChangingImage] = useState(false);
  const [draftOpacity, setDraftOpacity] = useState<number>();
  const sliderRef = useRef<HTMLInputElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const draftRevision = useRef(0);
  const sliderId = useId();
  const value = draftOpacity ?? opacity;
  const disabled = isLoading || !!error;

  const commitOpacity = useEffectEvent(async (next: number) => {
    const revision = ++draftRevision.current;
    setDraftOpacity(next);
    setOperationError(undefined);
    try {
      await setOpacity(next);
    } catch {
      if (revision === draftRevision.current) setOperationError("setting.preference.wallpaper.save-error");
    } finally {
      if (revision === draftRevision.current) setDraftOpacity(undefined);
    }
  });

  useEffect(() => {
    const slider = sliderRef.current;
    if (!slider) return;
    // A native range emits input while dragging and change when a keyboard or pointer edit commits.
    const onCommit = () => void commitOpacity(slider.valueAsNumber);
    slider.addEventListener("change", onCommit);
    return () => slider.removeEventListener("change", onCommit);
  }, []);

  const changeImage = async (file?: File) => {
    if (file && (!HOME_WALLPAPER_ACCEPT.split(",").includes(file.type) || file.size === 0 || file.size > MAX_HOME_WALLPAPER_BYTES)) {
      setOperationError("setting.preference.wallpaper.invalid-file");
      return;
    }
    setOperationError(undefined);
    setChangingImage(true);
    try {
      if (file) await setImage(file);
      else await reset();
    } catch {
      setOperationError("setting.preference.wallpaper.save-error");
    } finally {
      setChangingImage(false);
    }
  };

  return (
    <>
      <List.Item className="flex flex-col gap-2" aria-busy={isPending || isLoading}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-3">
            {imageUrl ? (
              <img src={imageUrl} alt="" className="h-10 w-14 shrink-0 rounded-mu-md object-cover" />
            ) : (
              <div className="grid h-10 w-14 shrink-0 place-items-center rounded-mu-md bg-mu-well text-mu-text-secondary">
                <ImageIcon size={18} aria-hidden="true" />
              </div>
            )}
            <div>
              <p className="mu-label">{t("setting.preference.wallpaper.title")}</p>
              <p aria-live="polite" className="mu-caption text-mu-text-secondary">
                {t(imageUrl ? "setting.preference.wallpaper.selected" : "setting.preference.wallpaper.formats")}
              </p>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <input
              ref={fileRef}
              type="file"
              hidden
              accept={HOME_WALLPAPER_ACCEPT}
              onChange={(event) => {
                const file = event.currentTarget.files?.[0];
                event.currentTarget.value = "";
                if (file) void changeImage(file);
              }}
            />
            <Button
              variant="neutral"
              size="sm"
              disabled={disabled || isPending || changingImage}
              focusableWhenDisabled
              onClick={() => fileRef.current?.click()}
            >
              {t(imageUrl ? "setting.preference.wallpaper.replace" : "setting.preference.wallpaper.upload")}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              disabled={disabled || isPending || changingImage || !imageUrl}
              focusableWhenDisabled
              onClick={() => void changeImage()}
            >
              {t("setting.preference.wallpaper.reset")}
            </Button>
          </div>
        </div>
        {error && (
          <div className="flex items-center justify-between gap-3">
            <p role="alert" className="mu-caption text-mu-danger">
              {t("setting.preference.wallpaper.load-error")}
            </p>
            <Button variant="neutral" size="sm" disabled={isLoading} onClick={() => void refetch()}>
              {t("common.retry")}
            </Button>
          </div>
        )}
        {operationError && (
          <p role="alert" className="mu-caption text-mu-danger">
            {t(operationError)}
          </p>
        )}
      </List.Item>
      <List.Item className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <label htmlFor={sliderId} className="mu-body">
            {t("setting.preference.wallpaper.opacity")}
          </label>
          <div className="flex w-full max-w-72 items-center gap-3">
            <input
              id={sliderId}
              ref={sliderRef}
              type="range"
              min={0}
              max={100}
              step={1}
              value={value}
              aria-valuetext={`${value}%`}
              disabled={disabled || changingImage || !imageUrl}
              className="h-7 min-w-0 flex-1 cursor-pointer rounded-sm accent-mu-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-mu-focus-edge disabled:cursor-default"
              onInput={(event) => {
                ++draftRevision.current;
                setDraftOpacity(event.currentTarget.valueAsNumber);
              }}
            />
            <span aria-hidden="true" className="w-[4ch] text-end mu-body tabular-nums">
              {value}%
            </span>
          </div>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <WallpaperPreview label={t("setting.preference.wallpaper.light-preview")} theme="light" imageUrl={imageUrl} opacity={value} />
          <WallpaperPreview label={t("setting.preference.wallpaper.dark-preview")} theme="dark" imageUrl={imageUrl} opacity={value} />
        </div>
      </List.Item>
    </>
  );
}
