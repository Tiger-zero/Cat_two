import { Button, Dialog, Spinner } from "@usememos/ui";
import { XIcon } from "lucide-react";
import { Suspense, useRef } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { useAppSidebar } from "@/contexts/AppSidebarContext";
import { useAuth } from "@/contexts/AuthContext";
import { useInstance } from "@/contexts/InstanceContext";
import { SETTINGS_SECTION_PARAM } from "@/router/routes";
import { useTranslate } from "@/utils/i18n";
import { lazyWithReload } from "@/utils/lazy";
import "./settings.css";

const SettingsContent = lazyWithReload(() => import("./SettingsContent"));

export default function SettingsDialog() {
  const t = useTranslate();
  const location = useLocation();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const { settingsOpen, settingsReturnFocus, closeSettings } = useAppSidebar();
  const { currentUser, isInitialized: authInitialized } = useAuth();
  const { isInitialized: instanceInitialized } = useInstance();
  const closeRef = useRef<HTMLButtonElement>(null);
  const linkedSection = searchParams.get(SETTINGS_SECTION_PARAM);
  const open = Boolean(currentUser && authInitialized && instanceInitialized && (settingsOpen || linkedSection !== null));

  const onOpenChange = (nextOpen: boolean) => {
    if (nextOpen) return;
    closeSettings();
    if (linkedSection === null) return;

    const updated = new URLSearchParams(searchParams);
    updated.delete(SETTINGS_SECTION_PARAM);
    const { pathname, hash, state } = location;
    void navigate({ pathname, hash, search: updated.toString() }, { replace: true, preventScrollReset: true, state });
  };

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup variant="bare" sheet={false} initialFocus={closeRef} finalFocus={settingsReturnFocus} className="settings-dialog">
        <Dialog.Title className="mu-visually-hidden">{t("common.settings")}</Dialog.Title>
        <Dialog.Close
          render={<Button ref={closeRef} className="settings-close" variant="ghost" icon={<XIcon />} aria-label={t("common.close")} />}
        />
        <Suspense
          fallback={
            <div className="grid flex-1 place-items-center" aria-busy="true">
              <Spinner />
            </div>
          }
        >
          <SettingsContent initialSection={linkedSection} />
        </Suspense>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
