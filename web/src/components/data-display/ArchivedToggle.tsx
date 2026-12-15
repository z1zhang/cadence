import { useTranslation } from "react-i18next";

import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

export type ArchiveScope = "all" | "active" | "archived";

/**
 * Status scope segmented switch shared by the subscription and equipment
 * lists. "active" is the umbrella for every non-archived state; the title
 * hints spell out exactly which statuses it contains.
 */
export function ArchivedToggle({
  value,
  onChange,
  allLabel,
  activeLabel,
  archivedLabel,
  activeHint,
  archivedHint,
}: {
  value: ArchiveScope;
  onChange: (scope: ArchiveScope) => void;
  allLabel: string;
  activeLabel: string;
  archivedLabel: string;
  activeHint?: string;
  archivedHint?: string;
}) {
  const { t } = useTranslation();

  return (
    <ToggleGroup
      type="single"
      value={value}
      onValueChange={(next) => {
        if (next === "all" || next === "active" || next === "archived") onChange(next);
      }}
      variant="outline"
      size="sm"
      aria-label={t("common.statusFilter")}
      className="shrink-0"
    >
      <ToggleGroupItem
        value="all"
        title={t("common.allStatuses")}
        className="flex-none whitespace-nowrap px-3"
      >
        {allLabel}
      </ToggleGroupItem>
      <ToggleGroupItem
        value="active"
        title={activeHint}
        className="flex-none whitespace-nowrap px-3"
      >
        {activeLabel}
      </ToggleGroupItem>
      <ToggleGroupItem
        value="archived"
        title={archivedHint}
        className="flex-none whitespace-nowrap px-3"
      >
        {archivedLabel}
      </ToggleGroupItem>
    </ToggleGroup>
  );
}
