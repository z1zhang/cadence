import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PlayIcon, PlusIcon, TrashIcon } from "lucide-react";
import { useState } from "react";

import { api, errorText, type ReminderRule } from "@/lib/api-client";
import type { components } from "@/api/schema";
import { PageHeader } from "@/components/layout/PageHeader";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";

type Job = components["schemas"]["ScheduledJob"];

// Intervals offered in the UI (seconds). Arbitrary values are accepted by
// the API (10s..24h); these are the ones that make sense for this workload.
const INTERVALS = [60, 300, 900, 3600, 10800, 21600, 43200, 86400];

/** "every 5 min" / "every 6 h" — the select and the status line share it. */
function intervalLabel(t: (key: string, opts?: Record<string, unknown>) => string, seconds: number) {
  return seconds < 3600
    ? t("automation.everyMinutes", { n: seconds / 60 })
    : t("automation.everyHours", { n: seconds / 3600 });
}

function relative(iso: string, locale: string): string {
  const minutes = Math.round((Date.now() - Date.parse(iso)) / 60_000);
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  if (Math.abs(minutes) < 60) return rtf.format(-minutes, "minute");
  const hours = Math.round(minutes / 60);
  if (Math.abs(hours) < 48) return rtf.format(-hours, "hour");
  return rtf.format(-Math.round(hours / 24), "day");
}

/**
 * Scheduled jobs: one card per job, holding both its schedule and its last
 * run, so the config and the status are never shown twice.
 */
export function AutomationPage() {
  const { t } = useTranslation();

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6">
      <PageHeader title={t("automation.title")} description={t("automation.subtitle")} />

      <ReminderCard />
      <ExchangeCard />
    </div>
  );
}

function useJobs() {
  return useQuery({
    queryKey: ["jobs"],
    queryFn: async () => {
      const { data, error } = await api.GET("/jobs");
      if (error) throw error;
      return data;
    },
    refetchInterval: 30_000,
  });
}

function useRunNow() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) => {
      const { data, error } = await api.POST("/jobs/{name}/run", {
        params: { path: { name } },
      });
      if (error) throw error;
      return data;
    },
    onSuccess: (_, name) => {
      toast.success(t("jobs.ran", { name: t(`jobs.${name}.name`) }));
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
      void queryClient.invalidateQueries({ queryKey: ["notifications"] });
    },
    onError: (err) => toast.error(errorText(err)),
  });
}

/** Last run + manual trigger, shown inside the job's own card. */
function JobFooter({ job }: { job?: Job }) {
  const { t, i18n } = useTranslation();
  const run = useRunNow();
  if (!job) return null;

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
      <div className="flex min-w-0 flex-col gap-0.5 text-xs">
        <span className="flex items-center gap-2">
          {job.running ? (
            <Badge variant="muted">{t("jobs.running")}</Badge>
          ) : job.last_error ? (
            <Badge variant="danger">{t("jobs.failed")}</Badge>
          ) : job.last_run_at ? (
            <Badge variant="success">{t("jobs.ok")}</Badge>
          ) : (
            <Badge variant="muted">{t("jobs.never")}</Badge>
          )}
          <span className="text-muted-foreground">
            {job.last_run_at
              ? t("jobs.lastRun", {
                  when: relative(job.last_run_at, i18n.language),
                  ms: job.last_duration_ms,
                })
              : ""}
            {job.last_detail ? ` · ${job.last_detail}` : ""}
          </span>
        </span>
        {job.last_error ? (
          <span className="text-destructive">{job.last_error}</span>
        ) : null}
      </div>
      <Button
        variant="outline"
        size="sm"
        disabled={run.isPending}
        onClick={() => run.mutate(job.name)}
      >
        <PlayIcon aria-hidden />
        {t("jobs.runNow")}
      </Button>
    </div>
  );
}

/** Reminder rules + when the reminder job scans and notifies. */
function ReminderCard() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [days, setDays] = useState("");
  const [at, setAt] = useState<string | null>(null);
  const { data: jobs } = useJobs();
  const reminders = jobs?.jobs.find((j) => j.name === "reminders");

  const rulesQuery = useQuery({
    queryKey: ["reminder-rules"],
    queryFn: async () => {
      const { data, error } = await api.GET("/reminder-rules");
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["reminder-rules"] });
    void queryClient.invalidateQueries({ queryKey: ["jobs"] });
  };

  const toggle = useMutation({
    mutationFn: async (rule: ReminderRule) => {
      const { error } = await api.PATCH("/reminder-rules/{id}", {
        params: { path: { id: rule.id } },
        body: { enabled: !rule.enabled },
      });
      if (error) throw error;
    },
    onSuccess: invalidate,
    onError: (err) => toast.error(errorText(err)),
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/reminder-rules/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: invalidate,
    onError: (err) => toast.error(errorText(err)),
  });

  const add = useMutation({
    mutationFn: async (offset: number) => {
      const { error } = await api.POST("/reminder-rules", {
        body: { offset_days: offset },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setDays("");
      invalidate();
      toast.success(t("automation.ruleAdded"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const setInterval = useMutation({
    mutationFn: async (seconds: number) => {
      const { error } = await api.PATCH("/jobs/{name}", {
        params: { path: { name: "reminders" } },
        body: { interval_seconds: seconds },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
      toast.success(t("automation.saved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const dailyAt = at ?? reminders?.daily_at ?? "";

  const saveAt = useMutation({
    mutationFn: async (value: string) => {
      const { error } = await api.PATCH("/jobs/{name}", {
        params: { path: { name: "reminders" } },
        body: { daily_at: value },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setAt(null);
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
      toast.success(t("automation.saved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const rules = rulesQuery.data?.reminder_rules ?? [];

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("automation.reminders.title")}</CardTitle>
        <CardDescription>{t("automation.reminders.desc")}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        <div className="flex flex-wrap items-end gap-4">
          <div className="flex flex-col gap-2">
            <Label>{t("automation.checkEvery")}</Label>
            <Select
              value={String(reminders?.interval_seconds ?? 60)}
              onValueChange={(v) => setInterval.mutate(Number(v))}
            >
              <SelectTrigger className="w-48" aria-label={t("automation.checkEvery")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {INTERVALS.map((s) => (
                  <SelectItem key={s} value={String(s)}>
                    {intervalLabel(t, s)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="reminders-at">{t("automation.reminders.at")}</Label>
            <div className="flex items-center gap-2">
              <Input
                id="reminders-at"
                type="time"
                className="w-32"
                value={dailyAt}
                onChange={(e) => setAt(e.target.value)}
              />
              <Button
                variant="outline"
                disabled={saveAt.isPending || at === null}
                onClick={() => saveAt.mutate(dailyAt)}
              >
                {t("common.save")}
              </Button>
              {reminders?.daily_at ? (
                <Button
                  variant="ghost"
                  disabled={saveAt.isPending}
                  onClick={() => saveAt.mutate("")}
                >
                  {t("automation.reminders.clearAt")}
                </Button>
              ) : null}
            </div>
          </div>
        </div>
        <p className="text-muted-foreground text-xs">{t("automation.reminders.atHint")}</p>

        <div className="flex flex-col gap-2">
          <Label>{t("automation.reminders.days")}</Label>
          {rulesQuery.isPending ? (
            <Skeleton className="h-24 w-full" />
          ) : (
            <div className="flex flex-col gap-2">
              {rules.map((rule) => (
                <div
                  key={rule.id}
                  className="flex items-center justify-between rounded-md border px-3 py-2"
                >
                  <span className="text-sm">
                    {rule.offset_days > 0
                      ? t("reminderSettings.daysBefore", { days: rule.offset_days })
                      : t("reminderSettings.onDay")}
                  </span>
                  <div className="flex items-center gap-1">
                    <Switch
                      aria-label={t("automation.reminders.toggle", { days: rule.offset_days })}
                      checked={rule.enabled}
                      disabled={toggle.isPending}
                      onCheckedChange={() => toggle.mutate(rule)}
                    />
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t("automation.reminders.remove", { days: rule.offset_days })}
                      disabled={remove.isPending}
                      onClick={() => remove.mutate(rule.id)}
                    >
                      <TrashIcon className="size-4" />
                    </Button>
                  </div>
                </div>
              ))}
              {rules.length === 0 ? (
                <p className="text-muted-foreground py-2 text-sm">{t("reminderSettings.empty")}</p>
              ) : null}
            </div>
          )}

          <div className="flex items-end gap-2">
            <Input
              type="number"
              min={0}
              max={60}
              className="w-24"
              placeholder="14"
              aria-label={t("automation.reminders.addDays")}
              value={days}
              onChange={(e) => setDays(e.target.value)}
            />
            <Button
              variant="outline"
              disabled={add.isPending || days === ""}
              onClick={() => add.mutate(Number(days))}
            >
              <PlusIcon aria-hidden />
              {t("automation.reminders.add")}
            </Button>
            <RefreshButton
              onClick={() => void rulesQuery.refetch()}
              fetching={rulesQuery.isFetching}
            />
          </div>
          <p className="text-muted-foreground text-xs">{t("automation.reminders.hint")}</p>
        </div>

        <JobFooter job={reminders} />
      </CardContent>
    </Card>
  );
}

/** Exchange sync schedule + its last run. */
function ExchangeCard() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { data: jobs } = useJobs();
  const sync = jobs?.jobs.find((j) => j.name === "exchange-sync");
  const [time, setTime] = useState<string | null>(null);

  const dailyAt = time ?? sync?.daily_at ?? "00:00";
  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ["jobs"] });

  const saveTime = useMutation({
    mutationFn: async (value: string) => {
      const { error } = await api.PATCH("/jobs/{name}", {
        params: { path: { name: "exchange-sync" } },
        body: { daily_at: value },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setTime(null);
      invalidate();
      toast.success(t("automation.saved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const setInterval = useMutation({
    mutationFn: async (seconds: number) => {
      const { error } = await api.PATCH("/jobs/{name}", {
        params: { path: { name: "exchange-sync" } },
        body: { interval_seconds: seconds },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      toast.success(t("automation.saved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("automation.exchange.title")}</CardTitle>
        <CardDescription>{t("automation.exchange.desc")}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        {/* Same order as the reminder card: interval first, then the
            time-of-day it acts at. */}
        <div className="flex flex-wrap items-end gap-4">
          <div className="flex flex-col gap-2">
            <Label>{t("automation.checkEvery")}</Label>
            <Select
              value={String(sync?.interval_seconds ?? 60)}
              onValueChange={(v) => setInterval.mutate(Number(v))}
            >
              <SelectTrigger className="w-48" aria-label={t("automation.checkEvery")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {INTERVALS.map((s) => (
                  <SelectItem key={s} value={String(s)}>
                    {intervalLabel(t, s)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="sync-at">{t("automation.exchange.at")}</Label>
            <div className="flex items-center gap-2">
              <Input
                id="sync-at"
                type="time"
                className="w-32"
                value={dailyAt}
                onChange={(e) => setTime(e.target.value)}
              />
              <Button
                variant="outline"
                disabled={saveTime.isPending || time === null}
                onClick={() => saveTime.mutate(dailyAt)}
              >
                {t("common.save")}
              </Button>
            </div>
          </div>
        </div>
        <p className="text-muted-foreground text-xs">{t("automation.exchange.hint")}</p>

        <JobFooter job={sync} />
      </CardContent>
    </Card>
  );
}

export const Component = AutomationPage;
