import React from "react";
import { cn } from "@/lib/utils";

interface SettingSectionProps {
  title: string;
  description?: string;
  children: React.ReactNode;
  className?: string;
  actions?: React.ReactNode;
}

const SettingSection: React.FC<SettingSectionProps> = ({ title, description, children, className, actions }) => {
  return (
    <div className={cn("mx-auto w-full min-w-0", className)}>
      <h1 className="settings-title mu-heading text-mu-text">{title}</h1>
      <div className="settings-groups flex min-w-0 flex-col">
        {(description || actions) && (
          <div className="flex flex-wrap items-start justify-between gap-3">
            {description && <p className="min-w-0 flex-[1_1_20rem] mu-caption text-mu-text-secondary">{description}</p>}
            {actions && <div className="ms-auto flex max-w-full flex-wrap items-center gap-2">{actions}</div>}
          </div>
        )}
        {children}
      </div>
    </div>
  );
};

export default SettingSection;
