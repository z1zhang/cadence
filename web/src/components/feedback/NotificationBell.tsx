import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { BellIcon, CheckCheckIcon } from "lucide-react";

import { api, errorText, type Notification } from "@/lib/api-client";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

/** Topbar bell: unread count (polled) + recent notifications. */
export function NotificationBell() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const { data } = useQuery({
    queryKey: ["notifications"],
    refetchInterval: 60_000,
    queryFn: async () => {
      const { data, error } = await api.GET("/notifications");
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ["notifications"] });

  const markRead = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.POST("/notifications/{id}/read", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: invalidate,
    onError: (err) => toast.error(errorText(err)),
  });

  const markAll = useMutation({
    mutationFn: async () => {
      const { error } = await api.POST("/notifications/read-all", {});
      if (error) throw error;
    },
    onSuccess: invalidate,
    onError: (err) => toast.error(errorText(err)),
  });

  const unread = data?.unread ?? 0;
  const items = data?.notifications ?? [];

  const dayLabel = (row: Notification) =>
    row.rule_offset_days > 0
      ? t("notifications.daysAhead", { days: row.rule_offset_days })
      : t("notifications.today");

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t("notifications.title")}
          className="relative"
        >
          <BellIcon />
          {unread > 0 && (
            <span className="bg-destructive text-destructive-foreground absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] font-semibold">
              {unread > 99 ? "99+" : unread}
            </span>
          )}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80">
        <DropdownMenuLabel className="flex items-center justify-between">
          <span>{t("notifications.title")}</span>
          {unread > 0 && (
            <Button
              variant="ghost"
              size="sm"
              className="h-6 text-xs"
              disabled={markAll.isPending}
              onClick={() => markAll.mutate()}
            >
              <CheckCheckIcon className="size-3.5" />
              {t("notifications.readAll")}
            </Button>
          )}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {items.length === 0 ? (
          <div className="text-muted-foreground px-2 py-6 text-center text-sm">
            {t("notifications.empty")}
          </div>
        ) : (
          items.slice(0, 10).map((n) => (
            <DropdownMenuItem
              key={n.id}
              className="flex flex-col items-start gap-0.5 py-2"
              onClick={() => {
                if (!n.read_at) markRead.mutate(n.id);
                void navigate(`/subscriptions?view=${n.subscription_id}`);
              }}
            >
              <span
                className={
                  n.read_at
                    ? "text-muted-foreground text-sm"
                    : "text-sm font-medium"
                }
              >
                {n.subscription_name} · {n.currency} {n.amount}
              </span>
              <span className="text-muted-foreground text-xs">
                {dayLabel(n)} · {n.period_end.slice(0, 10)}
              </span>
            </DropdownMenuItem>
          ))
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
