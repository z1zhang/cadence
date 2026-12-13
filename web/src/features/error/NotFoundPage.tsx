import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { CompassIcon } from "lucide-react";

import { EmptyState } from "@/components/feedback/EmptyState";
import { buttonVariants } from "@/components/ui/button";

/** Catch-all route: unknown URLs get a real page instead of the router's
 *  default developer error screen. */
export function NotFoundPage() {
  const { t } = useTranslation();
  return (
    <div className="flex min-h-[60vh] items-center justify-center">
      <EmptyState
        icon={<CompassIcon />}
        title={t("errors.pageNotFoundTitle")}
        description={t("errors.pageNotFoundDesc")}
        action={
          <Link to="/overview" className={buttonVariants({ variant: "outline", size: "sm" })}>
            {t("errors.goHome")}
          </Link>
        }
      />
    </div>
  );
}

export const Component = NotFoundPage;
