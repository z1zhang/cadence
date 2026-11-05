import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { api, errorText, type ReminderRule } from "@/lib/api-client";
import { ErrorState } from "@/components/feedback/ErrorState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";

// Reminder rules (plan §4.8): lead days before a renewal that trigger
// an in-app notification. The worker consumes these every minute.
export function RemindersSettingsPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["reminder-rules"],
    queryFn: async () => {
      const { data, error } = await api.GET("/reminder-rules");
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const toggle = useMutation({
    mutationFn: async (rule: ReminderRule) => {
      const { error } = await api.PATCH("/reminder-rules/{id}", {
        params: { path: { id: rule.id } },
        body: { enabled: !rule.enabled },
      });
      if (error) throw error;
    },
    onSuccess: () =>
      void queryClient.invalidateQueries({ queryKey: ["reminder-rules"] }),
    onError: (err) => toast.error(errorText(err)),
  });

  const rules = data?.reminder_rules ?? [];

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6">
      <PageHeader
        title={t("reminderSettings.title")}
        description={t("reminderSettings.subtitle")}
        actions={<RefreshButton onClick={() => void refetch()} fetching={isFetching} />}
      />

      {isPending ? (
        <Skeleton className="h-64 w-full" />
      ) : isError ? (
        <ErrorState
          message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
          onRetry={() => void refetch()}
        />
      ) : (
        <Card>
          <CardHeader>
            <CardTitle>{t("reminderSettings.rules")}</CardTitle>
            <CardDescription>{t("reminderSettings.rulesDesc")}</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-1">
            {rules.map((rule) => (
              <label
                key={rule.id}
                className="flex cursor-pointer items-center justify-between rounded-md border p-3"
              >
                <span className="text-sm font-medium">
                  {rule.offset_days > 0
                    ? t("reminderSettings.daysBefore", { days: rule.offset_days })
                    : t("reminderSettings.onDay")}
                </span>
                <Switch
                  checked={rule.enabled}
                  disabled={toggle.isPending}
                  onCheckedChange={() => toggle.mutate(rule)}
                />
              </label>
            ))}
            {rules.length === 0 && (
              <p className="text-muted-foreground py-6 text-center text-sm">
                {t("reminderSettings.empty")}
              </p>
            )}
          </CardContent>
        </Card>
      )}
    </div>
  );
}

export const Component = RemindersSettingsPage;
