import { ChartGanttIcon, LayoutGridIcon, ListIcon } from "lucide-react";
import { useTranslation } from "react-i18next";

import type { ViewMode } from "@/hooks/use-view-mode";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

/** List / cards / optional Gantt switch; pages persist with useViewMode. */
export function ViewModeToggle({
  value,
  onChange,
  allowGantt,
}: {
  value: ViewMode;
  onChange: (mode: ViewMode) => void;
  allowGantt?: boolean;
}) {
  const { t } = useTranslation();

  return (
    <ToggleGroup
      type="single"
      value={value}
      onValueChange={(next) => {
        // Radix clears the value when the active item is clicked again; the
        // list always needs a mode, so ignore the empty value.
        if (next === "list" || next === "cards" || (allowGantt && next === "gantt")) onChange(next);
      }}
      variant="outline"
      size="sm"
      aria-label={t("view.mode")}
    >
      <ToggleGroupItem value="list" aria-label={t("view.list")} title={t("view.list")}>
        <ListIcon />
      </ToggleGroupItem>
      <ToggleGroupItem value="cards" aria-label={t("view.cards")} title={t("view.cards")}>
        <LayoutGridIcon />
      </ToggleGroupItem>
      {allowGantt ? (
        <ToggleGroupItem value="gantt" aria-label={t("view.gantt")} title={t("view.gantt")}>
          <ChartGanttIcon />
        </ToggleGroupItem>
      ) : null}
    </ToggleGroup>
  );
}
