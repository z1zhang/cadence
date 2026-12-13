import { isRouteErrorResponse, Link, useRouteError } from "react-router";
import { useTranslation } from "react-i18next";

import { ErrorState } from "@/components/feedback/ErrorState";
import { buttonVariants } from "@/components/ui/button";

/**
 * Route-level error boundary. Without it react-router renders its default
 * "Unexpected Application Error" screen, which is English developer chrome
 * shown to end users.
 */
export function RouteError() {
  const { t } = useTranslation();
  const error = useRouteError();
  const notFound = isRouteErrorResponse(error) && error.status === 404;

  return (
    <div className="flex min-h-screen items-center justify-center p-6">
      <div className="w-full max-w-lg rounded-lg border">
        {notFound ? (
          <ErrorState message={t("errors.pageNotFoundDesc")} />
        ) : (
          <>
            <ErrorState
              message={t("errors.unexpectedDesc")}
              onRetry={() => window.location.reload()}
            />
            <div className="flex justify-center pb-6">
              <Link to="/overview" className={buttonVariants({ variant: "ghost", size: "sm" })}>
                {t("errors.goHome")}
              </Link>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
