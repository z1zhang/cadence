import { Link, useRouterState } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import {
  ChevronDownIcon,
  CreditCardIcon,
  LayoutDashboardIcon,
  LogOutIcon,
  MonitorIcon,
  MoonIcon,
  SunIcon,
} from "lucide-react";

import { useAuth } from "@/auth";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { setLanguage } from "@/i18n";
import { cn } from "@/lib/utils";
import { getTheme, setTheme, type ThemeMode } from "@/lib/theme";

const navItems = [
  { to: "/overview" as const, icon: LayoutDashboardIcon, key: "overview" },
  { to: "/subscriptions" as const, icon: CreditCardIcon, key: "subscriptions" },
];

export function AppSidebar() {
  const { t, i18n } = useTranslation();
  const { state, logout } = useAuth();
  const pathname = useRouterState({ select: (s) => s.location.pathname });

  const active = (to: string) => pathname === to || pathname.startsWith(to + "/");

  return (
    <aside className="bg-card hidden w-60 shrink-0 flex-col border-r md:flex">
      <div className="flex items-center gap-2.5 px-5 py-5">
        <div className="bg-primary text-primary-foreground flex size-7 items-center justify-center rounded-md">
          <CreditCardIcon className="size-4" aria-hidden />
        </div>
        <span className="text-[15px] font-semibold tracking-tight">SubTrack</span>
      </div>

      <nav className="flex flex-1 flex-col gap-0.5 px-3">
        {navItems.map((item) => (
          <Link
            key={item.key}
            to={item.to}
            className={cn(
              "flex items-center gap-2.5 rounded-md px-3 py-2 text-sm transition-colors",
              active(item.to)
                ? "bg-accent text-accent-foreground font-medium"
                : "text-muted-foreground hover:bg-accent hover:text-accent-foreground",
            )}
          >
            <item.icon className="size-4" aria-hidden />
            {t(`nav.${item.key}`)}
          </Link>
        ))}
      </nav>

      <div className="border-t p-3">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" className="h-auto w-full justify-between px-2 py-2">
              <span className="flex min-w-0 items-center gap-2.5">
                <span className="bg-muted flex size-7 shrink-0 items-center justify-center rounded-full text-xs font-semibold uppercase">
                  {(state.status === "authenticated" ? state.user : { email: "?", display_name: "" })
                    .display_name?.[0] ||
                    (state.status === "authenticated" ? state.user.email[0] : "?")}
                </span>
                <span className="truncate text-left text-sm font-normal">
                  {state.status === "authenticated"
                    ? state.user.display_name || state.user.email
                    : "…"}
                </span>
              </span>
              <ChevronDownIcon className="size-4 shrink-0 opacity-50" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-52">
            {state.status === "authenticated" && (
              <DropdownMenuLabel className="text-muted-foreground truncate text-xs font-normal">
                {state.user.email}
              </DropdownMenuLabel>
            )}

            <DropdownMenuRadioGroup
              value={getTheme()}
              onValueChange={(v) => setTheme(v as ThemeMode)}
            >
              <DropdownMenuSeparator />
              <DropdownMenuRadioItem value="light">
                <SunIcon /> {t("theme.light")}
              </DropdownMenuRadioItem>
              <DropdownMenuRadioItem value="dark">
                <MoonIcon /> {t("theme.dark")}
              </DropdownMenuRadioItem>
              <DropdownMenuRadioItem value="system">
                <MonitorIcon /> {t("theme.system")}
              </DropdownMenuRadioItem>
            </DropdownMenuRadioGroup>

            <DropdownMenuRadioGroup
              value={i18n.language}
              onValueChange={(v) => setLanguage(v as "en" | "zh")}
            >
              <DropdownMenuSeparator />
              <DropdownMenuRadioItem value="zh">中文</DropdownMenuRadioItem>
              <DropdownMenuRadioItem value="en">English</DropdownMenuRadioItem>
            </DropdownMenuRadioGroup>

            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onSelect={() => void logout()}>
              <LogOutIcon /> {t("nav.signOut")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </aside>
  );
}
