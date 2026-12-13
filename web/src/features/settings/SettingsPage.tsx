import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { CoinsIcon, DatabaseBackupIcon, PlugZapIcon } from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { PageHeader } from "@/components/layout/PageHeader";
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

      <div
        role="tablist"
        aria-label={t("settings.title")}
        className="bg-muted/60 flex gap-1 rounded-lg p-1"
      >
        {TABS.map(({ key, icon: Icon }) => {
          const selected = key === active;
          return (
            <button
              key={key}
              role="tab"
              type="button"
              aria-selected={selected}
              aria-controls={`panel-${key}`}
              onClick={() => {
                const next = new URLSearchParams(params);
                next.set("tab", key);
                setParams(next, { replace: true });
              }}
              className={
                "flex flex-1 items-center justify-center gap-2 rounded-md px-3 py-2 text-sm transition-colors " +
                (selected
                  ? "bg-background text-foreground shadow-sm"
                  : "text-muted-foreground hover:text-foreground")
              }
            >
              <Icon className="size-4 shrink-0" aria-hidden />
              {t(`settings.tabs.${key}`)}
            </button>
          );
        })}
      </div>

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
