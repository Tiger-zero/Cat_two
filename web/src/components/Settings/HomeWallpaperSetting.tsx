import { Button, List } from "@usememos/ui";
import { UploadIcon } from "lucide-react";
import { useEffect, useEffectEvent, useId, useRef, useState } from "react";
import { HOME_WALLPAPER_ACCEPT, MAX_HOME_WALLPAPER_BYTES, useHomeWallpaper } from "@/hooks/useHomeWallpaper";
import { type Translations, useTranslate } from "@/utils/i18n";
import HomePreview from "./HomePreview";

interface PreviewProps {
  theme: "light" | "dark";
  label: string;
  imageUrl: string;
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
        <img src={imageUrl} alt="" className="absolute inset-0 size-full object-cover" style={{ opacity: opacity / 100 }} />
        <HomePreview theme={theme} wallpaper />
      </div>
      <figcaption className="mt-1 text-center mu-caption text-mu-text-secondary">{label}</figcaption>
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
  const uploadButtonRef = useRef<HTMLButtonElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const draftRevision = useRef(0);
  const sliderId = useId();
  const value = draftOpacity ?? opacity;
  const hasImage = Boolean(imageUrl);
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
    if (!hasImage || !slider) return;
    // A native range emits input while dragging and change when a keyboard or pointer edit commits.
    const onCommit = () => void commitOpacity(slider.valueAsNumber);
    slider.addEventListener("change", onCommit);
    return () => slider.removeEventListener("change", onCommit);
  }, [hasImage]);

  const changeImage = async (file?: File) => {
    if (file && (!HOME_WALLPAPER_ACCEPT.split(",").includes(file.type) || file.size === 0 || file.size > MAX_HOME_WALLPAPER_BYTES)) {
      setOperationError("setting.preference.wallpaper.invalid-file");
      return;
    }
    setOperationError(undefined);
    setChangingImage(true);
    try {
      if (file) await setImage(file);
      else {
        await reset();
        ++draftRevision.current;
        setDraftOpacity(undefined);
        uploadButtonRef.current?.focus();
      }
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
            {imageUrl && <img src={imageUrl} alt="" className="h-9 w-11 shrink-0 rounded-mu-md object-cover" />}
            <div>
              <p className="mu-label">{t("setting.preference.wallpaper.title")}</p>
              <p aria-live="polite" className="mu-caption text-mu-text-secondary">
                {t(imageUrl ? "setting.preference.wallpaper.selected" : "setting.preference.wallpaper.formats")}
              </p>
            </div>
          </div>
          <div className="ms-auto flex flex-wrap justify-end gap-1">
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
              ref={uploadButtonRef}
              icon={<UploadIcon />}
              variant="neutral"
              disabled={disabled || isPending || changingImage}
              focusableWhenDisabled
              onClick={() => fileRef.current?.click()}
            >
              {t(imageUrl ? "setting.preference.wallpaper.replace" : "setting.preference.wallpaper.upload")}
            </Button>
            {imageUrl && (
              <Button
                variant="ghost"
                disabled={disabled || isPending || changingImage}
                focusableWhenDisabled
                onClick={() => void changeImage()}
              >
                {t("setting.preference.wallpaper.reset")}
              </Button>
            )}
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
      {imageUrl && (
        <List.Item className="@container">
          <div className="grid items-center gap-3 @min-[560px]:grid-cols-[37fr_58fr] @min-[560px]:gap-[5%]">
            <div className="flex min-w-0 flex-col gap-2">
              <label htmlFor={sliderId} className="mu-body">
                {t("setting.preference.wallpaper.opacity")}
              </label>
              <div className="flex w-full items-center gap-3">
                <input
                  id={sliderId}
                  ref={sliderRef}
                  type="range"
                  min={0}
                  max={100}
                  step={1}
                  value={value}
                  aria-valuetext={`${value}%`}
                  disabled={disabled || changingImage}
                  className="h-7 min-w-0 flex-1 cursor-pointer rounded-sm accent-(--memos-control-fill) focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-mu-focus-edge disabled:cursor-default"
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
          </div>
        </List.Item>
      )}
    </>
  );
}
