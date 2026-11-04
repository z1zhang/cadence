import { useTranslation } from "react-i18next";
import { Loader2Icon, RefreshCwIcon } from "lucide-react";

import { Button } from "@/components/ui/button";

/** Reloads the owning query (blueprint §6 actions). */
export function RefreshButton({
  onClick,
  fetching,
  variant = "ghost",
}: {
  onClick: () => void;
  fetching?: boolean;
  variant?: "ghost" | "outline" | "default";
}) {
  const { t } = useTranslation();
  return (
    <Button variant={variant} size="sm" onClick={onClick} disabled={fetching}>
      {fetching ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
      {t("common.refresh")}
    </Button>
  );
}
