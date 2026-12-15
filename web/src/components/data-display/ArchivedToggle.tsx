import { useTranslation } from "react-i18next";

import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

/**
 * Active / archived segmented switch shared by the subscription and equipment
 * lists, styled like the other shadcn toggles so the primary Tabs row stays
 * navigation-only.
 */
export function ArchivedToggle({
  archived,
  onChange,
  activeLabel,
  archivedLabel,
}: {
  archived: boolean;
  onChange: (archived: boolean) => void;
  activeLabel: string;
  archivedLabel: string;
}) {
  const { t } = useTranslation();

  return (
    <ToggleGroup
      type="single"
      value={archived ? "archived" : "active"}
      onValueChange={(next) => {
        if (next === "active") onChange(false);
        else if (next === "archived") onChange(true);
      }}
      variant="outline"
      size="sm"
      aria-label={t("common.statusFilter")}
    >
      <ToggleGroupItem value="active">{activeLabel}</ToggleGroupItem>
      <ToggleGroupItem value="archived">{archivedLabel}</ToggleGroupItem>
    </ToggleGroup>
  );
}
