import { useTranslation } from "react-i18next";
import { BellRingIcon, DatabaseBackupIcon, CoinsIcon } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

import { PageHeader } from "@/components/layout/PageHeader";
import { Separator } from "@/components/ui/separator";
import { CurrencySection } from "./CurrencySettingsPage";
import { RemindersSection } from "./RemindersSettingsPage";
import { DataSection } from "./DataSettingsPage";

function SettingsSection({ icon: Icon, title, children }: { icon: LucideIcon; title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-4">
      <h2 className="flex items-center gap-2 text-base font-semibold">
        <Icon className="text-muted-foreground size-4" aria-hidden />
        {title}
      </h2>
      {children}
    </section>
  );
}

// One settings entry point with in-page blocks: currency, reminders,
// data import/export (the sidebar keeps a single 设置 item).
export function SettingsPage() {
  const { t } = useTranslation();

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-8">
      <PageHeader
        title={t("settings.title")}
        description={t("settings.subtitle")}
      />

      <SettingsSection icon={CoinsIcon} title={t("currencySettings.title")}>
        <CurrencySection />
      </SettingsSection>

      <Separator />

      <SettingsSection icon={BellRingIcon} title={t("reminderSettings.title")}>
        <RemindersSection />
      </SettingsSection>

      <Separator />

      <SettingsSection icon={DatabaseBackupIcon} title={t("dataSettings.title")}>
        <DataSection />
      </SettingsSection>
    </div>
  );
}

export const Component = SettingsPage;
