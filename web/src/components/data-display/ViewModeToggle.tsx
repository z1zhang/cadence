import { LayoutGridIcon, ListIcon } from "lucide-react";
import { useTranslation } from "react-i18next";

import type { ViewMode } from "@/hooks/use-view-mode";
import { Button } from "@/components/ui/button";

/** List / cards switch; pages persist the value with useViewMode. */
export function ViewModeToggle({
  value,
  onChange,
}: {
  value: ViewMode;
  onChange: (mode: ViewMode) => void;
}) {
  const { t } = useTranslation();
  const options: { value: ViewMode; Icon: typeof ListIcon; label: string }[] = [
    { value: "list", Icon: ListIcon, label: t("view.list") },
    { value: "cards", Icon: LayoutGridIcon, label: t("view.cards") },
  ];

  return (
    <div
      role="group"
      aria-label={t("view.mode")}
      className="bg-muted/60 inline-flex items-center gap-0.5 rounded-lg p-0.5"
    >
      {options.map(({ value: mode, Icon, label }) => (
        <Button
          key={mode}
          type="button"
          size="icon-sm"
          variant={value === mode ? "secondary" : "ghost"}
          aria-label={label}
          aria-pressed={value === mode}
          title={label}
          onClick={() => onChange(mode)}
        >
          <Icon className="size-4" />
        </Button>
      ))}
    </div>
  );
}
