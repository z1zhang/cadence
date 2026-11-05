import { useState } from "react";
import { Link, Outlet, useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import {
  BellRingIcon,
  DatabaseBackupIcon,
  ChevronsLeftIcon,
  CreditCardIcon,
  LayoutDashboardIcon,
  LogOutIcon,
  MenuIcon,
  MonitorIcon,
  MoonIcon,
  ReceiptTextIcon,
  SettingsIcon,
  SunIcon,
  TagsIcon,
  WalletIcon,
} from "lucide-react";

import { useAuth } from "@/auth";
import { useTheme } from "@/app/theme";
import { NotificationBell } from "@/components/feedback/NotificationBell";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import { setLanguage } from "@/i18n";
import { cn } from "@/lib/utils";

const navItems = [
  { to: "/overview", icon: LayoutDashboardIcon, key: "overview" },
  { to: "/subscriptions", icon: CreditCardIcon, key: "subscriptions" },
  { to: "/payments", icon: ReceiptTextIcon, key: "payments" },
  { to: "/categories", icon: TagsIcon, key: "categories" },
  { to: "/payment-methods", icon: WalletIcon, key: "paymentMethods" },
  { to: "/settings/currency", icon: SettingsIcon, key: "settings" },
  { to: "/settings/reminders", icon: BellRingIcon, key: "reminders" },
  { to: "/settings/data", icon: DatabaseBackupIcon, key: "data" },
];

function currentTitle(pathname: string): string {
  const match = navItems.find(
    (n) => pathname === n.to || pathname.startsWith(n.to + "/"),
  );
  return match ? `nav.${match.key}` : "nav.overview";
}

function SidebarNav({ collapsed }: { collapsed: boolean }) {
  const { t } = useTranslation();
  const location = useLocation();
  const active = (to: string) =>
    location.pathname === to || location.pathname.startsWith(to + "/");

  return (
    <nav className="flex flex-1 flex-col gap-0.5 px-2">
      {navItems.map((item) => (
        <Link
          key={item.key}
          to={item.to}
          className={cn(
            "flex items-center rounded-md px-2.5 py-1.5 text-sm text-muted-foreground transition-colors hover:bg-accent hover:text-foreground",
            active(item.to) && "bg-accent font-medium text-foreground",
          )}
          title={collapsed ? t(`nav.${item.key}`) : undefined}
        >
          <item.icon className="size-4 shrink-0" aria-hidden />
          {!collapsed && <span className="ml-2.5 truncate">{t(`nav.${item.key}`)}</span>}
        </Link>
      ))}
    </nav>
  );
}

function TopbarActions() {
  const { t, i18n } = useTranslation();
  const { theme, setTheme } = useTheme();
  const { logout } = useAuth();
  const navigate = useNavigate();

  const themeIcon =
    theme === "dark" ? <MoonIcon /> : theme === "light" ? <SunIcon /> : <MonitorIcon />;

  return (
    <div className="ml-auto flex items-center gap-1">
      <NotificationBell />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={t("language.label")}>
            {themeIcon}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={() => setTheme("light")}>
            <SunIcon /> {t("theme.light")}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setTheme("dark")}>
            <MoonIcon /> {t("theme.dark")}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setTheme("system")}>
            <MonitorIcon /> {t("theme.system")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t("language.label")}
        onClick={() => setLanguage(i18n.language === "zh" ? "en" : "zh")}
      >
        <span className="text-xs font-semibold">{i18n.language === "zh" ? "EN" : "中"}</span>
      </Button>
      <Button
        variant="ghost"
        size="sm"
        onClick={() => {
          void logout().then(() => void navigate("/login", { replace: true }));
        }}
      >
        <LogOutIcon />
        <span className="hidden sm:inline">{t("nav.signOut")}</span>
      </Button>
    </div>
  );
}

export function AppShell() {
  const { t } = useTranslation();
  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const location = useLocation();

  return (
    <div className="flex h-dvh overflow-hidden">
      {/* Desktop sidebar */}
      <aside
        className={cn(
          "bg-card hidden shrink-0 flex-col border-r transition-[width] duration-200 md:flex",
          collapsed ? "w-14" : "w-56",
        )}
      >
        <div className="flex h-14 items-center gap-2.5 px-3">
          <div className="bg-primary text-primary-foreground flex size-7 shrink-0 items-center justify-center rounded-md">
            <CreditCardIcon className="size-4" aria-hidden />
          </div>
          {!collapsed && (
            <span className="text-base font-semibold tracking-wide">SubTrack</span>
          )}
        </div>
        <SidebarNav collapsed={collapsed} />
        <div className="border-t p-2">
          <Button
            variant="ghost"
            size="icon-sm"
            className="w-full justify-center"
            aria-label={t("common.collapse")}
            onClick={() => setCollapsed((v) => !v)}
          >
            <ChevronsLeftIcon
              className={cn("transition-transform", collapsed && "rotate-180")}
            />
          </Button>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        {/* Topbar */}
        <header className="bg-background flex h-14 shrink-0 items-center gap-2 border-b px-4">
          <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
            <SheetTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label="Menu" className="md:hidden">
                <MenuIcon />
              </Button>
            </SheetTrigger>
            <SheetContent side="left" className="p-0">
              <SheetHeader>
                <SheetTitle className="flex items-center gap-2.5 text-base">
                  <div className="bg-primary text-primary-foreground flex size-7 items-center justify-center rounded-md">
                    <CreditCardIcon className="size-4" aria-hidden />
                  </div>
                  SubTrack
                </SheetTitle>
              </SheetHeader>
              <div onClick={() => setMobileOpen(false)}>
                <SidebarNav collapsed={false} />
              </div>
            </SheetContent>
          </Sheet>
          <h1 className="truncate text-sm font-semibold">{t(currentTitle(location.pathname))}</h1>
          <TopbarActions />
        </header>

        {/* Content — the only scroll container */}
        <main className="min-h-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]">
          <div className="mx-auto max-w-7xl space-y-5 p-4 md:p-6">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  );
}
