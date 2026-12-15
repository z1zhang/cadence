import { useState } from "react";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import {
  ChevronsLeftIcon,
  CreditCardIcon,
  LayoutDashboardIcon,
  LogOutIcon,
  MenuIcon,
  MonitorIcon,
  MoonIcon,
  PackageIcon,
  SettingsIcon,
  SunIcon,
  TagsIcon,
  TimerIcon,
} from "lucide-react";

import { useAuth } from "@/auth";
import { useTheme } from "@/app/theme";
import { BrandMark } from "./BrandMark";
import { NotificationBell } from "@/components/feedback/NotificationBell";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { setLanguage } from "@/i18n";
import { cn } from "@/lib/utils";

type NavItem = {
  to: string;
  icon: typeof LayoutDashboardIcon;
  key: string;
};

// Grouped navigation, flat arrays (no nesting): business, a titled
// group, and a divider-separated tools group.
const businessItems: NavItem[] = [
  { to: "/overview", icon: LayoutDashboardIcon, key: "overview" },
  { to: "/subscriptions", icon: CreditCardIcon, key: "subscriptions" },
  { to: "/equipment", icon: PackageIcon, key: "equipment" },
];

const manageItems: NavItem[] = [
  { to: "/categories", icon: TagsIcon, key: "categories" },
  { to: "/automation", icon: TimerIcon, key: "automation" },
];

const toolItems: NavItem[] = [
  { to: "/settings", icon: SettingsIcon, key: "settings" },
];

const allNavItems = [...businessItems, ...manageItems, ...toolItems];

function currentTitle(pathname: string, search: string): string {
  // Bills are a view inside /subscriptions; the topbar title follows it so the
  // h1 matches the page header instead of claiming the tab is always 订阅.
  if (pathname === "/subscriptions" && new URLSearchParams(search).get("tab") === "payments") {
    return "nav.payments";
  }
  const match = allNavItems.find(
    (n) => pathname === n.to || pathname.startsWith(n.to + "/"),
  );
  return match ? `nav.${match.key}` : "nav.overview";
}

// One nav renderer for both the desktop rail and the mobile drawer.
function SidebarNav({
  collapsed,
  onNavigate,
}: {
  collapsed: boolean;
  onNavigate?: () => void;
}) {
  const { t } = useTranslation();

  const link = (item: NavItem) => {
    const navLink = (
      <NavLink
        to={item.to}
        end={item.to === "/overview"}
        onClick={onNavigate}
        className={({ isActive }) =>
          cn(
            "text-muted-foreground hover:bg-accent hover:text-foreground flex items-center rounded-md px-2.5 py-1.5 text-sm transition-colors",
            isActive && "bg-accent text-foreground font-medium",
            collapsed && "justify-center px-0 py-2",
          )
        }
      >
        <item.icon className="size-4 shrink-0" aria-hidden />
        {!collapsed && <span className="ml-2.5 truncate">{t(`nav.${item.key}`)}</span>}
      </NavLink>
    );

    return (
      <div key={item.to}>
        {collapsed ? (
          <Tooltip>
            <TooltipTrigger asChild>{navLink}</TooltipTrigger>
            <TooltipContent side="right">{t(`nav.${item.key}`)}</TooltipContent>
          </Tooltip>
        ) : (
          navLink
        )}
      </div>
    );
  };

  return (
    <nav
      className={cn(
        "flex flex-1 flex-col gap-0.5 py-2",
        // The nav area scrolls independently (the brand stays fixed);
        // on the desktop rail the tooltip needs unclipped overflow.
        collapsed ? "overflow-visible px-2" : "overflow-y-auto px-2",
      )}
    >
      {businessItems.map(link)}

      {/* Titled group: the title degrades to a divider when collapsed. */}
      {collapsed ? (
        <div className="bg-border my-2 mx-auto h-px w-6" aria-hidden />
      ) : (
        <div className="text-muted-foreground/70 mt-4 mb-1 px-2.5 text-[11px] font-medium tracking-wider uppercase">
          {t("nav.groupManage")}
        </div>
      )}
      {manageItems.map(link)}

      {/* Tools group: separated by a plain divider, no title. */}
      <div className="bg-border my-2 mx-2 h-px" aria-hidden />
      {toolItems.map(link)}
    </nav>
  );
}

function Brand({ collapsed }: { collapsed?: boolean }) {
  const { t } = useTranslation();
  return (
    <div className="flex h-14 shrink-0 items-center gap-2.5 px-3">
      {/* Same artwork as public/favicon.svg (see BrandMark). */}
      <BrandMark className="size-7 shrink-0" />
      {!collapsed && (
        <span className="text-base font-semibold tracking-wide">{t("app.name")}</span>
      )}
    </div>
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
      {/* Desktop rail: 224px <-> 56px, 200ms width transition. */}
      <aside
        className={cn(
          "bg-card hidden shrink-0 flex-col border-r transition-[width] duration-200 md:flex",
          collapsed ? "w-14" : "w-56",
        )}
      >
        <Brand collapsed={collapsed} />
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
              className={cn("transition-transform duration-200", collapsed && "rotate-180")}
            />
          </Button>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        {/* Topbar */}
        <header className="bg-background flex h-14 shrink-0 items-center gap-2 border-b px-4">
          {/* Mobile: hamburger opens the same navigation in a drawer. */}
          <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
            <SheetTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label="Menu" className="md:hidden">
                <MenuIcon />
              </Button>
            </SheetTrigger>
            <SheetContent side="left" className="flex w-64 flex-col p-0">
              <SheetHeader className="border-b">
                <SheetTitle className="flex items-center gap-2.5 text-base">
                  <Brand />
                </SheetTitle>
              </SheetHeader>
              <SidebarNav
                collapsed={false}
                onNavigate={() => setMobileOpen(false)}
              />
            </SheetContent>
          </Sheet>
          <h1 className="truncate text-sm font-semibold">
            {t(currentTitle(location.pathname, location.search))}
          </h1>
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
