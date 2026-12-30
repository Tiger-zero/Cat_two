import { Button } from "@usememos/ui";
import { ArrowLeftIcon, Settings2Icon } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import SidebarRow from "@/components/AppSidebar/SidebarRow";
import SidebarSection from "@/components/AppSidebar/SidebarSection";
import useCurrentUser from "@/hooks/useCurrentUser";
import useMediaQuery from "@/hooks/useMediaQuery";
import { User_Role } from "@/types/proto/api/user_service_pb";
import { useTranslate } from "@/utils/i18n";
import { resolveSettingSectionKey, SETTINGS_SECTIONS, type SettingSectionDefinition } from "./settingSections";

const basicSections = SETTINGS_SECTIONS.filter((section) => section.scope === "basic");
const adminSections = SETTINGS_SECTIONS.filter((section) => section.scope === "admin");

export default function SettingsContent({ initialSection }: { initialSection: string | null }) {
  const t = useTranslate();
  const user = useCurrentUser();
  const isAdmin = user?.role === User_Role.ADMIN;
  const wide = useMediaQuery(700);
  const [selectedKey, setSelectedKey] = useState(() =>
    initialSection === null && !wide ? null : resolveSettingSectionKey(initialSection),
  );
  const [inSection, setInSection] = useState(selectedKey !== null);
  const visibleSections = isAdmin ? SETTINGS_SECTIONS : basicSections;
  const activeSection = visibleSections.find((section) => section.key === selectedKey) ?? basicSections[0];
  const ActiveSection = activeSection.component;
  const contentRef = useRef<HTMLElement>(null);
  const navRef = useRef<HTMLElement>(null);
  const backRef = useRef<HTMLButtonElement>(null);
  const showDetail = wide || inSection;
  // Keep edits on return to the directory. Defer first load until a section opens.
  const mountDetail = wide || selectedKey !== null;
  const wasShowingDetail = useRef(showDetail);

  useLayoutEffect(() => {
    if (contentRef.current) contentRef.current.scrollTop = 0;
  }, [activeSection.key]);

  useLayoutEffect(() => {
    if (wasShowingDetail.current === showDetail) return;
    wasShowingDetail.current = showDetail;
    if (wide) return;
    if (showDetail) backRef.current?.focus();
    else navRef.current?.querySelector<HTMLButtonElement>("button[data-checked]")?.focus();
  }, [showDetail, wide]);

  const renderSections = (sections: SettingSectionDefinition[]) =>
    sections.map((section) => (
      <SidebarRow
        key={section.key}
        icon={section.icon}
        label={t(section.labelKey)}
        state={mountDetail && section.key === activeSection.key ? "checked" : "idle"}
        onClick={() => {
          setSelectedKey(section.key);
          setInSection(true);
        }}
      />
    ));

  return (
    <div className="settings-panes" data-wide={wide || undefined}>
      <nav ref={navRef} aria-label={t("common.settings")} hidden={!wide && inSection} className="settings-navigation">
        <div aria-hidden="true" className="settings-title mu-title flex items-center gap-3">
          <Settings2Icon className="mu-icon text-mu-primary" />
          {t("common.settings")}
        </div>
        <div className="flex flex-col gap-6">
          <SidebarSection label={t("common.basic")}>{renderSections(basicSections)}</SidebarSection>
          {isAdmin && <SidebarSection label={t("common.admin")}>{renderSections(adminSections)}</SidebarSection>}
        </div>
      </nav>
      {!wide && inSection && (
        <Button
          ref={backRef}
          className="settings-back"
          variant="ghost"
          icon={<ArrowLeftIcon />}
          aria-label={t("setting.back-to-list")}
          onClick={() => setInSection(false)}
        />
      )}
      <section ref={contentRef} aria-label={t(activeSection.labelKey)} className="settings-content" hidden={!showDetail}>
        {mountDetail && <ActiveSection key={activeSection.key} />}
      </section>
    </div>
  );
}
