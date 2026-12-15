import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { CoinsIcon, DatabaseBackupIcon, PlugZapIcon } from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { PageHeader } from "@/components/layout/PageHeader";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { CurrencySection } from "./CurrencySettingsPage";
import { DataSection } from "./DataSettingsPage";
import { DataSourcesSection } from "./DataSourcesSettingsPage";

type TabKey = "currency" | "sources" | "data";

const TABS: { key: TabKey; icon: LucideIcon }[] = [
  { key: "currency", icon: CoinsIcon },
  { key: "sources", icon: PlugZapIcon },
  { key: "data", icon: DatabaseBackupIcon },
];

/**
 * Settings as three tabs instead of one long scroll: currency (base
 * currency, conversion, rate table), data sources, and import/export.
 * The active tab lives in ?tab= so a refresh keeps the same view.
 */
export function SettingsPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();

  const raw = params.get("tab");
  const active: TabKey = raw === "sources" || raw === "data" ? raw : "currency";

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6">
      <PageHeader title={t("settings.title")} description={t("settings.subtitle")} />

      <Tabs
        value={active}
        onValueChange={(value) => {
          const next = new URLSearchParams(params);
          next.set("tab", value);
          setParams(next, { replace: true });
        }}
      >
        <TabsList className="w-full">
          {TABS.map(({ key, icon: Icon }) => (
            <TabsTrigger key={key} value={key} className="flex-1">
              <Icon className="size-4 shrink-0" aria-hidden />
              {t(`settings.tabs.${key}`)}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      <p className="text-muted-foreground -mt-3 text-xs">{t(`settings.tabs.${active}Desc`)}</p>

      <div role="tabpanel" id={`panel-${active}`} aria-labelledby={active}>
        {active === "currency" ? <CurrencySection /> : null}
        {active === "sources" ? <DataSourcesSection /> : null}
        {active === "data" ? <DataSection /> : null}
      </div>
    </div>
  );
}

export const Component = SettingsPage;
