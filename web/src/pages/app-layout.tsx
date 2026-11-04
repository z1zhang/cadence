import { useEffect } from "react";
import { Outlet, Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { CreditCard, Languages, LogOut } from "lucide-react";

import { useAuth } from "@/auth";
import { Button } from "@/components/ui";
import { setLanguage } from "@/i18n";

const nav = [
  { to: "/subscriptions" as const, label: "Subscriptions", icon: CreditCard },
  // Categories / payment-methods pages follow in Task 10; the API layer
  // is ready.
];

export function AppLayout() {
  const { t, i18n } = useTranslation();
  const { state, logout } = useAuth();
  const navigate = useNavigate();
  const pathname = useRouterState({ select: (s) => s.location.pathname });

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
        <p className="text-sm text-muted-foreground">{t("common.loading")}</p>
      </div>
    );
  }

  const active = (to: string) =>
    pathname === to || (to !== "/" && pathname.startsWith(to + "/"));

  return (
    <div className="flex min-h-screen">
      <aside className="hidden w-56 shrink-0 flex-col border-r border-border md:flex">
        <div className="flex items-center gap-2 px-4 py-4">
          <CreditCard className="h-5 w-5" aria-hidden />
          <span className="font-semibold">SubTrack</span>
        </div>
        <nav className="flex flex-1 flex-col gap-1 px-2">
          {nav.map((item) => (
            <Link
              key={item.label}
              to={item.to}
              className={`flex items-center gap-2 rounded-md px-3 py-2 text-sm ${
                active(item.to) ? "bg-accent font-medium" : "hover:bg-accent"
              }`}
            >
              <item.icon className="h-4 w-4" aria-hidden />
              {t("nav.subscriptions")}
            </Link>
          ))}
        </nav>
        <div className="border-t border-border p-3">
          <div className="mb-2 truncate px-1 text-sm" title={state.user.email}>
            {state.user.display_name || state.user.email}
          </div>
          <div className="flex items-center justify-between gap-1">
            <Button
              variant="ghost"
              size="sm"
              className="flex-1 justify-start gap-2"
              onClick={() => void logout().then(() => navigate({ to: "/login" }))}
            >
              <LogOut className="h-4 w-4" aria-hidden />
              {t("nav.signOut")}
            </Button>
          </div>
          <Button
            variant="ghost"
            size="sm"
            className="mt-1 w-full justify-start gap-2"
            aria-label={t("language.label")}
            onClick={() => setLanguage(i18n.language === "zh" ? "en" : "zh")}
          >
            <Languages className="h-4 w-4" aria-hidden />
            {i18n.language === "zh" ? "English" : "中文"}
          </Button>
        </div>
      </aside>
      <main className="min-w-0 flex-1">
        <div className="mx-auto max-w-5xl px-6 py-8">
          <Outlet />
        </div>
      </main>
    </div>
  );
}
