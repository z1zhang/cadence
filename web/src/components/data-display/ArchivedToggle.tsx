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
    >
      <ToggleGroupItem value="all" title={t("common.allStatuses")}>
        {allLabel}
      </ToggleGroupItem>
      <ToggleGroupItem value="active" title={activeHint}>
        {activeLabel}
      </ToggleGroupItem>
      <ToggleGroupItem value="archived" title={archivedHint}>
        {archivedLabel}
      </ToggleGroupItem>
    </ToggleGroup>
  );
}
