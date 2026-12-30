import { useState } from "react";
import { differenceInCalendarDays, format, parseISO } from "date-fns";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  ArchiveIcon,
  ExternalLinkIcon,
  PencilIcon,
  RotateCcwIcon,
  Trash2Icon,
} from "lucide-react";
import { api, errorText } from "@/lib/api-client";
import { fetchAllPayments } from "@/lib/payments";
import {
  getDefaultRenewalPeriod,
  getNextRenewalDate,
  getPaidThroughDate,
} from "@/lib/subscription-dates";
import { dictionaryLabel as categoryLabel, useDictionary } from "@/hooks/use-dictionary";
import { EntityIcon } from "@/components/data-display/EntityIcon";
import { TagBadges } from "@/components/data-display/TagBadges";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { ErrorState } from "@/components/feedback/ErrorState";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  BillingCycleBadge,
  DateFormat,
  MoneyDisplay,
} from "@/components/data-display/money";
import {
  AutoRenewBadge,
  ManualRenewBadge,
  SubscriptionStatusBadge,
} from "@/components/data-display/StatusBadge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  DateRangePicker,
  type DateRangeValue,
} from "@/components/ui/date-range-picker";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { Sheet, SheetContent } from "@/components/ui/sheet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SubscriptionForm, type SubscriptionFormValues } from "./SubscriptionForm";
import { SubscriptionBillsPanel } from "./SubscriptionBillsPanel";
import { SubscriptionGantt } from "./SubscriptionGantt";
import { ChargeDialog } from "./PaymentDialogs";

type RenewalDraft = { amount: string; period: DateRangeValue };

/** Exact decimal string → integer scaled by 1e6 (display sums only). */
const SCALE = 1_000_000n;
function decimalToScaled(value: string): bigint {
  const negative = value.startsWith("-");
  const raw = negative ? value.slice(1) : value;
  const [whole, frac = ""] = raw.split(".");
  const digits = (frac + "000000").slice(0, 6);
  const n = BigInt(whole || "0") * SCALE + BigInt(digits);
  return negative ? -n : n;
}

/** Scaled integer → decimal string with two fraction digits. */
function scaledToDecimal(n: bigint): string {
  const negative = n < 0n;
  const abs = negative ? -n : n;
  const whole = abs / SCALE;
  const frac = (abs % SCALE).toString().padStart(6, "0").slice(0, 2);
  return `${negative ? "-" : ""}${whole}.${frac}`;
}

/** Subscription details as a right-side drawer (list, timeline and alerts open it). */
export function SubscriptionDetailDialog({
  subscriptionId,
  onOpenChange,
}: {
  /** null keeps the dialog closed. */
  subscriptionId: string | null;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <Sheet open={!!subscriptionId} onOpenChange={onOpenChange}>
      <SheetContent
        side="right"
        resizable
        resizeLabel={t("common.resizeDrawer")}
        className="flex w-full max-w-full flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
      >
        <div className="detail-drawer-enter flex-1 overflow-y-auto p-6">
          {subscriptionId ? (
            <SubscriptionDetailBody
              key={subscriptionId}
              id={subscriptionId}
              onClose={() => onOpenChange(false)}
            />
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
  );
}

function SubscriptionDetailBody({
  id,
  onClose,
}: {
  id: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { data: dictionary = [] } = useDictionary();
  const categories = dictionary.filter((item) => item.kind === "subscription_category");
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const [editOpen, setEditOpen] = useState(false);
  const [confirmRenew, setConfirmRenew] = useState(false);
  const [renewDraft, setRenewDraft] = useState<RenewalDraft>({
    amount: "",
    period: {},
  });
  const [quickPaymentOpen, setQuickPaymentOpen] = useState(false);
  const [tab, setTab] = useState<"overview" | "bills">("overview");
  // The payment list starts collapsed: the summary row is enough until the
  // user asks for the individual records.

  const { data, isLoading, isError, error, refetch } = useQuery({
    queryKey: ["subscriptions", id],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
      return data;
    },
  });

  // Fetch the complete ledger for this subscription, page by page. The tab
  // shows all periods at once, so the summary and groups must not be
  // truncated to the first 100 bills.
  const { data: payments, isLoading: paymentsLoading } = useQuery({
    queryKey: ["payments", "by-subscription", id, "all"],
    queryFn: () => fetchAllPayments(id),
  });

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
  };

  const transition = useMutation({
    mutationFn: async (action: "pause" | "resume" | "cancel" | "uncancel") => {
      const params = { params: { path: { id } } };
      const call = {
        pause: () => api.POST("/subscriptions/{id}/pause", params),
        resume: () => api.POST("/subscriptions/{id}/resume", params),
        cancel: () => api.POST("/subscriptions/{id}/cancel", params),
        uncancel: () => api.POST("/subscriptions/{id}/uncancel", params),
      }[action];
      const { data, error } = await call();
      if (error) throw error;
      return data;
    },
    onSuccess: (_d, action) => {
      invalidate();
      toast.success(t(`toast.${action}`));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  // Renewal books the next period as a bill. The bill's billing period is
  // what moves the bill-driven next renewal date, while the running period
  // and its progress stay untouched.
  const renew = useMutation({
    mutationFn: async (values: RenewalDraft) => {
      const periodStart = values.period.start;
      const periodEnd = values.period.end;
      if (!periodStart || !periodEnd) {
        throw new Error(t("errors.billingPeriodRequired"));
      }
      const { data, error } = await api.POST("/subscriptions/{id}/renew", {
        params: { path: { id } },
        body: {
          next_period_start: periodStart,
          next_period_end: periodEnd,
        },
      });
      if (error) throw error;

      const renewed = data?.subscription;
      if (!renewed) {
        throw new Error(t("subscriptionDetail.renewPaidFailed", {
          message: t("common.error"),
        }));
      }
      const paidPeriodStart = (renewed.renewal_period_start ?? periodStart).slice(0, 10);
      const paidPeriodEnd = (renewed.renewal_period_end ?? periodEnd).slice(0, 10);
      const { error: payError } = await api.POST("/payments", {
        body: {
          subscription_id: id,
          amount: values.amount.trim(),
          currency: renewed.currency,
          paid_at: format(new Date(), "yyyy-MM-dd"),
          billing_kind: "cycle",
          billing_period_start: paidPeriodStart,
          billing_period_end: paidPeriodEnd,
        },
      });
      if (payError) {
        throw new Error(
          t("subscriptionDetail.renewPaidFailed", { message: errorText(payError) }),
        );
      }
      return data;
    },
    onSuccess: (renewed) => {
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      const until = renewed?.subscription?.renewal_period_end;
      const throughDate = until ? format(parseISO(until), "yyyy-MM-dd") : null;
      toast.success(
        throughDate
          ? t("subscriptionDetail.renewDoneWithPaymentThrough", { date: throughDate })
          : t("subscriptionDetail.renewDoneWithPayment"),
      );
      setConfirmRenew(false);
    },
    onError: (err) => {
      // The period may already be renewed even when this fires.
      invalidate();
      toast.error(err instanceof Error ? err.message : errorText(err));
    },
  });

  const update = useMutation({
    mutationFn: async (values: SubscriptionFormValues) => {
      const body: Record<string, unknown> = {
        ...values,
        billing_interval: Number(values.billing_interval),
      };
      const { data, error } = await api.PATCH("/subscriptions/{id}", {
        params: { path: { id } },
        body,
      });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("toast.subscriptionSaved"));
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      setEditOpen(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const archive = useMutation({
    mutationFn: async () => {
      const { error } = await api.POST("/subscriptions/{id}/archive", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      toast.success(t("toast.archived"));
      onClose();
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const remove = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE("/subscriptions/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      toast.success(t("toast.deleted"));
      onClose();
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const restore = useMutation({
    mutationFn: async () => {
      const { error } = await api.POST("/subscriptions/{id}/restore", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      toast.success(t("toast.restored"));
      onClose();
    },
    onError: (err) => toast.error(errorText(err)),
  });

  if (isLoading) {
    return (
      <div className="flex flex-col gap-6">
        <DialogHeader>
          <DialogTitle>{t("common.loading")}</DialogTitle>
        </DialogHeader>
        <Skeleton className="h-9 w-64" />
        <Skeleton className="h-56 w-full" />
      </div>
    );
  }
  if (isError || !data?.subscription) {
    // A 404 is a real "gone"; anything else is a transport/server failure
    // and gets a retry instead of a misleading "not found".
    const status = (error as { error?: { status?: number } } | null)?.error?.status;
    const notFound = status === 404;
    return (
      <div className="flex flex-col gap-4">
        <DialogHeader>
          <DialogTitle>{notFound ? t("common.notFound") : t("common.error")}</DialogTitle>
        </DialogHeader>
        {notFound ? null : (
          <ErrorState message={errorText(error)} onRetry={() => void refetch()} />
        )}
      </div>
    );
  }

  const s = data.subscription;
  const archived = s.status === "cancelled" || s.status === "expired";
  const live = s.status === "active" || s.status === "trial";
  const trialDaysLeft = s.trial_end
    ? differenceInCalendarDays(parseISO(s.trial_end), new Date())
    : null;

  // "按月" for one unit, "每 3 个月" otherwise.
  const cycleLabel = s.permanent
    ? t("cycle.permanent")
    : s.billing_interval === 1
      ? t(`cycle.${s.billing_unit}`)
      : t("subscriptionDetail.everyN", {
          count: s.billing_interval,
          unit: t(`subscriptionDetail.units.${s.billing_unit}`),
        });

  // How far through the current paid period we are.
  const period = (() => {
    if (!s.current_period_end) return null;
    const start = parseISO(s.current_period_start);
    const end = parseISO(s.current_period_end);
    const total = differenceInCalendarDays(end, start);
    if (total <= 0) return null;
    const elapsed = Math.min(Math.max(differenceInCalendarDays(new Date(), start), 0), total);
    return { total, elapsed, percent: Math.round((elapsed / total) * 100) };
  })();

  // One date answers "when do I need to act next": the end of all coverage,
  // including periods queued by early renewals. The running period's range
  // and progress stay in their own block above.
  const renewDate = getPaidThroughDate(s);
  const nextRenewal = getNextRenewalDate(s);
  const coverageEnd = renewDate?.slice(0, 10);
  const openRenewDialog = () => {
    setRenewDraft({
      amount: s.amount,
      period: getDefaultRenewalPeriod(s) ?? {},
    });
    setConfirmRenew(true);
  };
  const renewAmount = renewDraft.amount.trim();
  const renewAmountError = !/^\d+(\.\d+)?$/.test(renewAmount)
    ? t("errors.amountFormat")
    : Number(renewAmount) <= 0
      ? t("errors.amountPositive")
      : null;
  const renewPeriodError =
    !renewDraft.period.start || !renewDraft.period.end
      ? t("errors.billingPeriodRequired")
      : renewDraft.period.start >= renewDraft.period.end
        ? t("errors.billingPeriodOrder")
        : coverageEnd && renewDraft.period.start < coverageEnd
          ? t("subscriptionDetail.renewStartTooEarly", { date: coverageEnd })
          : null;
  const nextDays = renewDate
    ? differenceInCalendarDays(parseISO(renewDate), new Date())
    : null;
  const showRenewalStatus = !s.permanent && !!renewDate;
  const showModeBadge =
    (live || s.status === "paused") && !s.cancel_at_period_end;
  const renewalLabel = nextRenewal
    ? t("subscriptionDetail.nextRenewal")
    : t("subscriptionDetail.serviceThrough");
  const renewalHint =
    s.status === "paused"
      ? t("subscriptionDetail.pausedBillingHint")
      : s.cancel_at_period_end
        ? t("subscriptionDetail.cancelAtEndHint")
        : null;
  const countdownClass = (days: number | null) =>
    days !== null && days >= 0 && days <= 3
      ? "font-medium text-amber-600 dark:text-amber-400"
      : "text-muted-foreground";
  const paymentsCount = payments?.total ?? 0;
  const { netPaid, lastPaidAt } = (() => {
    const rows = (payments?.payments ?? []).filter(
      (p) => p.currency === s.currency,
    );
    let net = 0n;
    let last: string | null = null;
    for (const p of rows) {
      const amount = decimalToScaled(p.amount);
      net += p.record_type === "refund" ? -amount : amount;
      if (!last || Date.parse(p.paid_at) > Date.parse(last)) last = p.paid_at;
    }
    return { netPaid: scaledToDecimal(net), lastPaidAt: last };
  })();

  const row = (label: string, value: React.ReactNode) => (
    <div className="flex justify-between gap-4 py-2.5 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="text-right">{value}</span>
    </div>
  );

  return (
    <div className="flex flex-col gap-5">
      <DialogHeader>
        <DialogTitle>
          <span className="flex flex-wrap items-center gap-2">
            <EntityIcon
              src={s.logo_url}
              categoryIcon={categories.find((c) => c.id === s.category_id)?.icon}
              className="size-6"
            />
            {s.name}
            <SubscriptionStatusBadge status={s.status} />
            <BillingCycleBadge
              interval={s.billing_interval}
              unit={s.billing_unit}
              permanent={s.permanent}
            />
            {archived ? (
              <Badge variant="muted">{t("subscriptions.archivedBadge")}</Badge>
            ) : null}
          </span>
        </DialogTitle>
        {s.description ? <DialogDescription>{s.description}</DialogDescription> : null}
      </DialogHeader>

      <div className="flex flex-wrap items-center gap-2 border-b pb-4">
        <div className="flex flex-wrap items-center gap-2">
        {archived ? (
          <Button
            variant="outline"
            size="sm"
            disabled={restore.isPending}
            onClick={() => restore.mutate()}
          >
            <RotateCcwIcon aria-hidden />
            {t("subscriptionDetail.actions.restore")}
          </Button>
        ) : (
          <>
            <Button variant="outline" size="sm" onClick={() => setEditOpen(true)}>
              <PencilIcon aria-hidden />
              {t("subscriptionDetail.actions.edit")}
            </Button>
            {live && !s.permanent && (
              <>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={transition.isPending}
                  onClick={() => transition.mutate("pause")}
                >
                  {t("subscriptionDetail.actions.pause")}
                </Button>
                {s.cancel_at_period_end ? (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={transition.isPending}
                    onClick={() => transition.mutate("uncancel")}
                  >
                    {t("subscriptionDetail.actions.undoCancel")}
                  </Button>
                ) : (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={transition.isPending}
                    onClick={() => transition.mutate("cancel")}
                  >
                    {t("subscriptionDetail.actions.cancel")}
                  </Button>
                )}
                <Button
                  variant="outline"
                  size="sm"
                  disabled={transition.isPending}
                  onClick={openRenewDialog}
                >
                  {t("subscriptionDetail.actions.renew")}
                </Button>
              </>
            )}
            {s.status === "paused" && !s.permanent && (
              <Button
                variant="outline"
                size="sm"
                disabled={transition.isPending}
                onClick={() => transition.mutate("resume")}
              >
                {t("subscriptionDetail.actions.resume")}
              </Button>
            )}
            <Button
              variant="outline"
              size="sm"
              disabled={archive.isPending}
              onClick={() => setConfirmArchive(true)}
            >
              <ArchiveIcon aria-hidden />
              {t("subscriptionDetail.actions.archive")}
            </Button>
          </>
        )}
        </div>
        <Button
          variant="destructive-outline"
          size="sm"
          className="ml-auto"
          disabled={remove.isPending}
          onClick={() => setConfirmDelete(true)}
        >
          <Trash2Icon aria-hidden />
          {t("subscriptionDetail.actions.delete")}
        </Button>
      </div>

      <Tabs
        value={tab}
        onValueChange={(value) => setTab(value as "overview" | "bills")}
      >
        <TabsList className="w-full">
          <TabsTrigger value="overview">{t("subscriptionDetail.overviewTab")}</TabsTrigger>
          <TabsTrigger value="bills">
            {t("subscriptionDetail.billsTab")}
            {!paymentsLoading ? ` (${paymentsCount})` : ""}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="overview" className="flex flex-col gap-4">
          <div className="grid grid-cols-1 gap-4">
        <Card>
          <CardHeader>
            <CardTitle>{t("subscriptionDetail.billing")}</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-5">
            {/* Headline: what it costs, per what cycle, normalized both ways. */}
            <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-1">
              <div className="flex items-baseline gap-2">
                <MoneyDisplay
                  amount={s.amount}
                  currency={s.currency}
                  className="text-2xl font-semibold tabular-nums"
                />
                <span className="text-muted-foreground text-sm">{cycleLabel}</span>
              </div>
              {!s.permanent ? (
                <div className="text-muted-foreground flex items-center gap-1 text-xs">
                  <span>{t("subscriptionDetail.perMonth")}</span>
                  <MoneyDisplay amount={s.monthly_amount ?? s.amount} currency={s.currency} />
                  <span aria-hidden>·</span>
                  <span>{t("subscriptionDetail.perYear")}</span>
                  <MoneyDisplay amount={s.yearly_amount ?? s.amount} currency={s.currency} />
                </div>
              ) : null}
            </div>

            {/* The running period and its progress never include queued cycles. */}
            {period && (
              <div className="flex flex-col gap-1.5">
                <div className="text-muted-foreground flex items-center justify-between text-xs">
                  <span>
                    {t("subscriptionDetail.currentPeriod")} · <DateFormat date={s.current_period_start} />
                    {" – "}
                    <DateFormat date={s.current_period_end!} />
                  </span>
                  <span className="tabular-nums">
                    {t("subscriptionDetail.daysElapsed", {
                      elapsed: period.elapsed,
                      total: period.total,
                    })}
                  </span>
                </div>
                <div className="bg-muted h-1.5 w-full overflow-hidden rounded-full">
                  <div
                    className="bg-primary h-full rounded-full transition-[width]"
                    style={{ width: `${period.percent}%` }}
                  />
                </div>
              </div>
            )}

            {/* One primary date: coverage after all prepaid cycles. */}
            {showRenewalStatus && renewDate ? (
              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-3 text-sm">
                  <span className="flex flex-wrap items-center gap-1.5">
                    <span className="text-muted-foreground">{renewalLabel}</span>
                    <DateFormat date={renewDate} />
                    {showModeBadge ? (
                      s.auto_renew ? (
                        <AutoRenewBadge />
                      ) : (
                        <ManualRenewBadge />
                      )
                    ) : null}
                  </span>
                  <span className={`text-xs tabular-nums ${countdownClass(nextDays)}`}>
                    {nextDays === null
                      ? null
                      : nextDays >= 0
                        ? t("subscriptionDetail.daysLeft", { days: nextDays })
                        : t("subscriptionDetail.overdue", { days: -nextDays })}
                  </span>
                </div>
                {renewalHint ? (
                  <p className="text-muted-foreground text-xs">{renewalHint}</p>
                ) : null}
              </div>
            ) : null}

            <div className="divide-y divide-border">
              {row(
                t("subscriptionDetail.category"),
                s.category_id
                  ? (categoryLabel(categories, s.category_id) ?? "—")
                  : t("subscriptionDetail.uncategorized"),
              )}
              {s.tags.length > 0
                ? row(t("tags.label"), <TagBadges tags={s.tags} />)
                : null}
              {row(t("subscriptionDetail.startDate"), <DateFormat date={s.start_date} />)}
              {/* Trial is only mentioned when one exists; no empty placeholder. */}
              {s.trial_end
                ? row(
                    t("subscriptionDetail.trialEnd"),
                    <span className="tabular-nums">
                      <DateFormat date={s.trial_end} />
                      {trialDaysLeft !== null && trialDaysLeft >= 0 ? (
                        <span className="text-muted-foreground">
                          {" · "}
                          {t("subscriptionDetail.trialDaysLeft", { days: trialDaysLeft })}
                        </span>
                      ) : null}
                    </span>,
                  )
                : null}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{t("subscriptions.gantt.title")}</CardTitle>
            <CardDescription>{t("subscriptions.gantt.detailHint")}</CardDescription>
          </CardHeader>
          <CardContent>
            <SubscriptionGantt subscriptions={[s]} compact />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{t("subscriptionDetail.details")}</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-3 text-sm">
            {s.notes && (
              <>
                <div>
                  <div className="text-muted-foreground mb-1 text-xs font-medium uppercase tracking-wide">
                    {t("subscriptionDetail.notes")}
                  </div>
                  <p className="whitespace-pre-wrap break-words">{s.notes}</p>
                </div>
                <Separator />
              </>
            )}
            <div className="flex flex-col gap-2">
              {s.website_url && (
                <a
                  href={s.website_url}
                  target="_blank"
                  rel="noreferrer"
                  className="text-primary flex items-center gap-1.5 text-sm underline-offset-4 hover:underline"
                >
                  <ExternalLinkIcon className="size-3.5" aria-hidden />
                  {t("subscriptionDetail.website")}
                </a>
              )}
              {s.management_url && (
                <a
                  href={s.management_url}
                  target="_blank"
                  rel="noreferrer"
                  className="text-primary flex items-center gap-1.5 text-sm underline-offset-4 hover:underline"
                >
                  <ExternalLinkIcon className="size-3.5" aria-hidden />
                  {t("subscriptionDetail.manage")}
                </a>
              )}
              {!s.website_url && !s.management_url && !s.notes && (
                <p className="text-muted-foreground">—</p>
              )}
            </div>
          </CardContent>
        </Card>
          </div>
        </TabsContent>
        <TabsContent value="bills" className="flex flex-col gap-4">
          <SubscriptionBillsPanel
            subscription={s}
            payments={payments?.payments ?? []}
            loading={paymentsLoading}
            summary={{ count: paymentsCount, netPaid, lastPaidAt }}
            onAdd={() => setQuickPaymentOpen(true)}
          />
        </TabsContent>
      </Tabs>

      {/* Edit: nested dialog with the shared form. */}
      <Dialog open={editOpen} onOpenChange={setEditOpen}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("subscriptionForm.editTitle")}</DialogTitle>
            <DialogDescription>{s.name}</DialogDescription>
          </DialogHeader>
          <SubscriptionForm
            initial={s}
            submitting={update.isPending}
            submitLabel={t("common.save")}
            cancelLabel={t("common.cancel")}
            onSubmit={(values) => update.mutate(values)}
            onCancel={() => setEditOpen(false)}
          />
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={t("common.confirmDelete", { name: s.name })}
        description={t("subscriptionDetail.deleteHint")}
        confirmLabel={t("subscriptionDetail.actions.delete")}
        destructive
        onConfirm={() => remove.mutate()}
      />

      <ConfirmDialog
        open={confirmArchive}
        onOpenChange={setConfirmArchive}
        title={t("common.confirmArchive", { name: s.name })}
        description={t("subscriptionDetail.archiveHint")}
        confirmLabel={t("subscriptionDetail.actions.archive")}
        onConfirm={() => archive.mutate()}
      />

      {/* Renewal: choose the next period and amount, then book its bill. */}
      <Dialog open={confirmRenew} onOpenChange={setConfirmRenew}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("subscriptionDetail.renewTitle")}</DialogTitle>
            <DialogDescription>{t("subscriptionDetail.renewDesc")}</DialogDescription>
          </DialogHeader>

          <div className="grid gap-4">
            <div className="grid gap-1.5">
              <Label htmlFor="renew-amount">{t("subscriptionDetail.renewAmount")}</Label>
              <div className="relative">
                <Input
                  id="renew-amount"
                  inputMode="decimal"
                  className="pr-14"
                  value={renewDraft.amount}
                  aria-invalid={!!renewAmountError}
                  onChange={(event) =>
                    setRenewDraft((draft) => ({
                      ...draft,
                      amount: event.target.value,
                    }))
                  }
                />
                <span className="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center text-xs">
                  {s.currency}
                </span>
              </div>
              {renewAmountError ? (
                <p className="text-destructive text-xs">{renewAmountError}</p>
              ) : null}
            </div>

            <div className="grid gap-1.5">
              <Label htmlFor="renew-period">{t("subscriptionDetail.renewPeriod")}</Label>
              <DateRangePicker
                id="renew-period"
                value={renewDraft.period}
                placeholder={t("payments.selectBillingPeriod")}
                aria-invalid={!!renewPeriodError}
                className="sm:w-full"
                onChange={(period) =>
                  setRenewDraft((draft) => ({ ...draft, period }))
                }
              />
              {renewPeriodError ? (
                <p className="text-destructive text-xs">{renewPeriodError}</p>
              ) : null}
            </div>
          </div>

          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirmRenew(false)}>
              {t("common.cancel")}
            </Button>
            <Button
              disabled={renew.isPending || !!renewAmountError || !!renewPeriodError}
              onClick={() => renew.mutate(renewDraft)}
            >
              {renew.isPending ? t("common.saving") : t("subscriptionDetail.actions.renew")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {quickPaymentOpen ? (
        <ChargeDialog
          open={quickPaymentOpen}
          onOpenChange={setQuickPaymentOpen}
          payments={payments?.payments ?? []}
          initialSubscription={{
            id: s.id,
            name: s.name,
            amount: s.amount,
            currency: s.currency,
            permanent: s.permanent,
            current_period_start: s.current_period_start,
            current_period_end: s.current_period_end,
          }}
        />
      ) : null}
    </div>
  );
}
