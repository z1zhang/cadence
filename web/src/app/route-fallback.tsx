import { useTranslation } from "react-i18next";

/** Shown while the first lazy route chunk is being loaded. */
export function RouteFallback() {
  const { t } = useTranslation();
  return (
    <div className="flex min-h-screen items-center justify-center" role="status" aria-live="polite">
      <div className="border-primary size-6 animate-spin rounded-full border-2 border-t-transparent" />
      <span className="sr-only">{t("common.loading")}</span>
    </div>
  );
}
