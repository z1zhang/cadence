import { useEffect } from "react";
import { Outlet, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";

import { AppSidebar } from "@/components/layout/app-sidebar";
import { Toaster } from "@/components/ui/sonner";
import { useAuth } from "@/auth";

export function AppLayout() {
  const { t } = useTranslation();
  const { state } = useAuth();
  const navigate = useNavigate();

  // Route guard: once the session check resolves, anonymous visitors go
  // to /login. While "loading" we render nothing to avoid flashes.
  useEffect(() => {
    if (state.status === "anonymous") {
      void navigate({ to: "/login", replace: true });
    }
  }, [state.status, navigate]);

  if (state.status !== "authenticated") {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <p className="text-muted-foreground animate-pulse text-sm">{t("common.loading")}</p>
      </div>
    );
  }

  return (
    <div className="bg-background flex min-h-screen">
      <AppSidebar />
      <main className="min-w-0 flex-1">
        <div className="mx-auto max-w-6xl px-6 py-8 lg:px-10 lg:py-10">
          <Outlet />
        </div>
      </main>
      <Toaster />
    </div>
  );
}
