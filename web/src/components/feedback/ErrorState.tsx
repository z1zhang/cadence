import { useTranslation } from "react-i18next";
import { AlertTriangleIcon, RefreshCwIcon } from "lucide-react";

import { Button } from "@/components/ui/button";

/** Error placeholder with a retry action (blueprint §6 ②). */
export function ErrorState({ message, onRetry }: { message?: string; onRetry?: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col items-center justify-center gap-2 px-6 py-12 text-center">
      <AlertTriangleIcon className="text-muted-foreground/60 size-8" aria-hidden />
      <div className="text-sm font-medium">{message ?? t("common.error")}</div>
      {onRetry && (
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RefreshCwIcon />
          {t("common.retry")}
        </Button>
      )}
    </div>
  );
}
