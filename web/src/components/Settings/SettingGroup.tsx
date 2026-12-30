import React, { useId } from "react";
import { cn } from "@/lib/utils";
import { SettingGroupTitleContext } from "./SettingList";

interface SettingGroupProps {
  title?: string;
  description?: string;
  children: React.ReactNode;
  className?: string;
  actions?: React.ReactNode;
}

const SettingGroup: React.FC<SettingGroupProps> = ({ title, description, children, className, actions }) => {
  const titleId = useId();
  return (
    <div className={cn("flex min-w-0 flex-col gap-2.5", className)}>
      {(title || description || actions) && (
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
          {(title || description) && (
            <div className="flex min-w-0 flex-[1_1_auto] flex-col gap-1">
              {title && (
                <h2 id={titleId} className="settings-group-title mu-label text-mu-text">
                  {title}
                </h2>
              )}
              {description && <p className="max-w-[65ch] mu-caption text-mu-text-secondary">{description}</p>}
            </div>
          )}
          {actions && <div className="ms-auto flex max-w-full flex-wrap items-center gap-2">{actions}</div>}
        </div>
      )}
      <SettingGroupTitleContext.Provider value={title ? titleId : undefined}>
        <div className="flex min-w-0 flex-col gap-3">{children}</div>
      </SettingGroupTitleContext.Provider>
    </div>
  );
};

export default SettingGroup;
