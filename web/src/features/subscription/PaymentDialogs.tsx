import { useEffect, useMemo } from "react";
import { format } from "date-fns";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import { api, errorText, type Payment, type Subscription } from "@/lib/api-client";
import { CurrencySelect } from "@/components/data-display/CurrencySelect";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { DatePicker } from "@/components/ui/date-picker";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";

// Payment dialogs reused by subscription detail and other payment flows.

export type BillingKind = Payment["billing_kind"];

type BillingCycleOption = { start: string; end: string };

const BILLING_KINDS: BillingKind[] = ["cycle", "adjustment", "one_time"];

function day(value?: string | null) {
  return value ? value.slice(0, 10) : "";
}

function sortCycles(options: BillingCycleOption[]) {
  return [...options].sort(
    (a, b) => b.start.localeCompare(a.start) || b.end.localeCompare(a.end),
  );
}

function billingCycleOptions(
  subscription: {
    permanent: boolean;
    current_period_start?: string | null;
    current_period_end?: string | null;
  },
  payments: Payment[],
  excludePaymentId?: string,
): BillingCycleOption[] {
  const byKey = new Map<string, BillingCycleOption>();
  for (const payment of payments) {
    if (payment.record_type !== "charge") continue;
    if (payment.id === excludePaymentId) continue;
    if ((payment.billing_kind ?? "cycle") !== "cycle") continue;
    const start = day(payment.billing_period_start);
    const end = day(payment.billing_period_end);
    if (start && end) byKey.set(`${start}|${end}`, { start, end });
  }
  const currentStart = day(subscription.current_period_start);
  const currentEnd = day(subscription.current_period_end);
  if (!subscription.permanent && currentStart && currentEnd) {
    byKey.set(`${currentStart}|${currentEnd}`, { start: currentStart, end: currentEnd });
  }
  return sortCycles([...byKey.values()]);
}

function pickBaseCycle(
  options: BillingCycleOption[],
  previousStart: string,
  previousEnd: string,
): BillingCycleOption | null {
  if (previousStart && previousEnd) {
    const exact = options.find(
      (option) => option.start === previousStart && option.end === previousEnd,
    );
    if (exact) return exact;
    const containing = options.find(
      (option) => option.start <= previousStart && previousEnd <= option.end,
    );
    if (containing) return containing;
  }
  return options[0] ?? null;
}

function defaultServiceDates(cycle: BillingCycleOption) {
  const today = format(new Date(), "yyyy-MM-dd");
  const inCycle = today >= cycle.start && today < cycle.end;
  return {
    start: inCycle ? today : cycle.start,
    end: cycle.end,
  };
}

function isWithinCycle(start: string, end: string, cycle: BillingCycleOption) {
  return !!start && !!end && start >= cycle.start && end <= cycle.end;
}

export type InitialChargeSubscription = {
  id: string;
  name: string;
  amount: string;
  currency: string;
  permanent: boolean;
  current_period_start: string;
  current_period_end?: string | null;
};

// ChargeDialog records a new charge for the subscription being viewed.
// The linked subscription and currency are fixed; the backend resolves
// the exchange-rate snapshot for foreign-currency subscriptions.
export function ChargeDialog({
  open,
  onOpenChange,
  initialSubscription,
  payments = [],
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  initialSubscription: InitialChargeSubscription;
  payments?: Payment[];
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const initialKind: BillingKind =
    initialSubscription.permanent || !initialSubscription.current_period_end
      ? "one_time"
      : "cycle";
  const cycleOptions = useMemo(
    () => billingCycleOptions(initialSubscription, payments),
    [initialSubscription, payments],
  );
  const currentCycle = useMemo<BillingCycleOption | null>(() => {
    const start = day(initialSubscription.current_period_start);
    const end = day(initialSubscription.current_period_end);
    if (!initialSubscription.permanent && start && end) return { start, end };
    return cycleOptions[0] ?? null;
  }, [cycleOptions, initialSubscription]);
  const makeDefaults = () => ({
    amount: initialSubscription.amount,
    paid_at: format(new Date(), "yyyy-MM-dd"),
    billing_kind: initialKind,
    billing_period_start:
      initialKind === "cycle" ? (currentCycle?.start ?? "") : "",
    billing_period_end: initialKind === "cycle" ? (currentCycle?.end ?? "") : "",
    service_period_start: "",
    service_period_end: "",
    transaction_id: "",
    notes: "",
  });

  const schema = useMemo(
    () =>
      z
        .object({
          amount: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
          paid_at: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
          billing_kind: z.enum(["cycle", "adjustment", "one_time"]),
          billing_period_start: z.string().optional(),
          billing_period_end: z.string().optional(),
          service_period_start: z.string().optional(),
          service_period_end: z.string().optional(),
          transaction_id: z.string().optional(),
          notes: z.string().optional(),
        })
        .superRefine((values, ctx) => {
          const periodStart = (values.billing_period_start ?? "").trim();
          const periodEnd = (values.billing_period_end ?? "").trim();
          const serviceStart = (values.service_period_start ?? "").trim();
          const serviceEnd = (values.service_period_end ?? "").trim();
          if (values.billing_kind === "cycle" && (!periodStart || !periodEnd)) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_start"],
              message: t("errors.billingPeriodRequired"),
            });
          } else if (periodStart && periodEnd && periodStart >= periodEnd) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_end"],
              message: t("errors.billingPeriodOrder"),
            });
          }
          if (values.billing_kind === "adjustment") {
            if (!periodStart || !periodEnd) {
              ctx.addIssue({
                code: "custom",
                path: ["billing_period_start"],
                message: t("errors.billingPeriodRequired"),
              });
            }
            if (!serviceStart || !serviceEnd) {
              ctx.addIssue({
                code: "custom",
                path: ["service_period_start"],
                message: t("errors.servicePeriodPair"),
              });
            } else if (serviceStart >= serviceEnd) {
              ctx.addIssue({
                code: "custom",
                path: ["service_period_end"],
                message: t("errors.servicePeriodOrder"),
              });
            } else if (
              periodStart &&
              periodEnd &&
              (serviceStart < periodStart || serviceEnd > periodEnd)
            ) {
              ctx.addIssue({
                code: "custom",
                path: ["service_period_start"],
                message: t("errors.servicePeriodRange"),
              });
            }
          }
        }),
    [t],
  );
  type ChargeForm = z.infer<typeof schema>;

  const {
    register,
    handleSubmit,
    control,
    getValues,
    reset,
    setValue,
    watch,
    formState: { errors },
  } = useForm<ChargeForm>({
    resolver: zodResolver(schema),
    defaultValues: makeDefaults(),
  });
  const kind = watch("billing_kind");
  const periodStart = watch("billing_period_start");
  const periodEnd = watch("billing_period_end");

  const setServiceDefaults = (cycle: BillingCycleOption) => {
    const defaults = defaultServiceDates(cycle);
    setValue("service_period_start", defaults.start, { shouldDirty: true });
    setValue("service_period_end", defaults.end, { shouldDirty: true });
  };

  const changeKind = (next: BillingKind) => {
    const previousKind = getValues("billing_kind");
    const oldStart = getValues("billing_period_start") ?? "";
    const oldEnd = getValues("billing_period_end") ?? "";
    const oldServiceStart = getValues("service_period_start") ?? "";
    const oldServiceEnd = getValues("service_period_end") ?? "";
    setValue("billing_kind", next, { shouldDirty: true });
    if (next === "cycle") {
      setValue("service_period_start", "", { shouldDirty: true });
      setValue("service_period_end", "", { shouldDirty: true });
      if (!oldStart || !oldEnd) {
        const cycle = currentCycle ?? cycleOptions[0];
        if (cycle) {
          setValue("billing_period_start", cycle.start, { shouldDirty: true });
          setValue("billing_period_end", cycle.end, { shouldDirty: true });
        }
      }
      return;
    }
    if (next === "one_time") {
      setValue("billing_period_start", "", { shouldDirty: true });
      setValue("billing_period_end", "", { shouldDirty: true });
      setValue("service_period_start", "", { shouldDirty: true });
      setValue("service_period_end", "", { shouldDirty: true });
      return;
    }
    const cycle = pickBaseCycle(cycleOptions, oldStart, oldEnd);
    if (!cycle) return;
    setValue("billing_period_start", cycle.start, { shouldDirty: true });
    setValue("billing_period_end", cycle.end, { shouldDirty: true });
    if (previousKind !== "adjustment" && isWithinCycle(oldStart, oldEnd, cycle) &&
      (oldStart !== cycle.start || oldEnd !== cycle.end)) {
      setValue("service_period_start", oldStart, { shouldDirty: true });
      setValue("service_period_end", oldEnd, { shouldDirty: true });
    } else if (
      previousKind === "adjustment" &&
      isWithinCycle(oldServiceStart, oldServiceEnd, cycle)
    ) {
      setValue("service_period_start", oldServiceStart, { shouldDirty: true });
      setValue("service_period_end", oldServiceEnd, { shouldDirty: true });
    } else {
      setServiceDefaults(cycle);
    }
  };

  const selectBaseCycle = (key: string) => {
    const [start, end] = key.split("|");
    if (!start || !end) return;
    const cycle = { start, end };
    setValue("billing_period_start", start, { shouldDirty: true });
    setValue("billing_period_end", end, { shouldDirty: true });
    const serviceStart = getValues("service_period_start") ?? "";
    const serviceEnd = getValues("service_period_end") ?? "";
    if (!isWithinCycle(serviceStart, serviceEnd, cycle)) {
      setServiceDefaults(cycle);
    }
  };

  const create = useMutation({
    mutationFn: async (values: ChargeForm) => {
      const body: {
        amount: string;
        currency: string;
        paid_at: string;
        subscription_id: string;
        billing_kind: BillingKind;
        transaction_id?: string;
        notes?: string;
        billing_period_start?: string;
        billing_period_end?: string;
        service_period_start?: string;
        service_period_end?: string;
      } = {
        amount: values.amount,
        currency: initialSubscription.currency,
        paid_at: values.paid_at,
        subscription_id: initialSubscription.id,
        billing_kind: values.billing_kind,
      };
      if (values.transaction_id) body.transaction_id = values.transaction_id;
      if (values.notes) body.notes = values.notes;
      if (
        values.billing_kind !== "one_time" &&
        values.billing_period_start &&
        values.billing_period_end
      ) {
        body.billing_period_start = values.billing_period_start;
        body.billing_period_end = values.billing_period_end;
      }
      if (
        values.billing_kind === "adjustment" &&
        values.service_period_start &&
        values.service_period_end
      ) {
        body.service_period_start = values.service_period_start;
        body.service_period_end = values.service_period_end;
      }
      const { data, error } = await api.POST("/payments", { body });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("toast.paymentCreated"));
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      reset(makeDefaults());
      onOpenChange(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const err = (msg?: string) => (msg ? <p className="text-destructive text-sm">{msg}</p> : null);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("payments.newCharge")}</DialogTitle>
          <DialogDescription>{t("payments.chargeDesc")}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => create.mutate(v))(e)}
        >
          <div className="flex flex-col gap-2">
            <Label>{t("payments.subscription")}</Label>
            <Select value={initialSubscription.id} disabled>
              <SelectTrigger aria-label={t("payments.subscription")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={initialSubscription.id}>{initialSubscription.name}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div className="flex flex-col gap-2">
              <Label htmlFor="charge-amount">{t("payments.amount")}</Label>
              <Input
                id="charge-amount"
                inputMode="decimal"
                placeholder={t("payments.amountPlaceholder")}
                aria-invalid={!!errors.amount}
                {...register("amount")}
              />
              {err(errors.amount?.message)}
            </div>
            <div className="flex flex-col gap-2">
              <Label>{t("payments.currency")}</Label>
              <CurrencySelect
                value={initialSubscription.currency}
                onValueChange={() => undefined}
                disabled
              />
            </div>
          </div>

          <div className="flex flex-col gap-2">
            <Label htmlFor="charge-billing-kind">{t("payments.billingKind")}</Label>
            <Select value={kind} onValueChange={(value) => changeKind(value as BillingKind)}>
              <SelectTrigger id="charge-billing-kind" aria-label={t("payments.billingKind")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {BILLING_KINDS.map((option) => (
                  <SelectItem
                    key={option}
                    value={option}
                    disabled={
                      (option === "cycle" && initialSubscription.permanent) ||
                      (option === "adjustment" && cycleOptions.length === 0)
                    }
                  >
                    {t(`payments.billingKinds.${option}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">
              {t(`payments.billingKindHints.${kind}`)}
            </p>
          </div>

          <div
            className={
              kind === "one_time"
                ? "grid grid-cols-1 gap-4"
                : "grid grid-cols-1 gap-4 sm:grid-cols-3"
            }
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor="charge-paid-at">{t("payments.paidAt")}</Label>
              <Controller
                control={control}
                name="paid_at"
                render={({ field }) => (
                  <DatePicker
                    id="charge-paid-at"
                    value={field.value}
                    onChange={field.onChange}
                    placeholder={t("payments.paidAt")}
                    clearable={false}
                    aria-invalid={!!errors.paid_at}
                  />
                )}
              />
              {err(errors.paid_at?.message)}
            </div>
            {kind === "cycle" ? (
              <>
                <div className="flex flex-col gap-2">
                  <Label htmlFor="charge-period-start">{t("payments.periodStart")}</Label>
                  <Controller
                    control={control}
                    name="billing_period_start"
                    render={({ field }) => (
                      <DatePicker
                        id="charge-period-start"
                        value={field.value}
                        onChange={(next) => field.onChange(next ?? "")}
                        placeholder={t("payments.periodStart")}
                        disabled={initialSubscription.permanent}
                        aria-invalid={!!errors.billing_period_start}
                      />
                    )}
                  />
                  {err(errors.billing_period_start?.message)}
                </div>
                <div className="flex flex-col gap-2">
                  <Label htmlFor="charge-period-end">{t("payments.periodEnd")}</Label>
                  <Controller
                    control={control}
                    name="billing_period_end"
                    render={({ field }) => (
                      <DatePicker
                        id="charge-period-end"
                        value={field.value}
                        onChange={(next) => field.onChange(next ?? "")}
                        placeholder={t("payments.periodEnd")}
                        disabled={initialSubscription.permanent}
                        aria-invalid={!!errors.billing_period_end}
                      />
                    )}
                  />
                  {err(errors.billing_period_end?.message)}
                </div>
              </>
            ) : null}
            {kind === "adjustment" ? (
              <div className="flex flex-col gap-2 sm:col-span-2">
                <Label>{t("payments.billingCycle")}</Label>
                <Select
                  value={
                    periodStart && periodEnd ? `${periodStart}|${periodEnd}` : undefined
                  }
                  onValueChange={selectBaseCycle}
                >
                  <SelectTrigger aria-label={t("payments.billingCycle")}>
                    <SelectValue placeholder={t("payments.billingCyclePlaceholder")} />
                  </SelectTrigger>
                  <SelectContent>
                    {cycleOptions.map((cycle) => (
                      <SelectItem
                        key={`${cycle.start}|${cycle.end}`}
                        value={`${cycle.start}|${cycle.end}`}
                      >
                        {cycle.start} – {cycle.end}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {err(errors.billing_period_start?.message)}
              </div>
            ) : null}
          </div>
          {kind === "adjustment" ? (
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-2">
                <Label htmlFor="charge-service-start">
                  {t("payments.servicePeriodStart")}
                </Label>
                <Controller
                  control={control}
                  name="service_period_start"
                  render={({ field }) => (
                    <DatePicker
                      id="charge-service-start"
                      value={field.value}
                      onChange={(next) => field.onChange(next ?? "")}
                      placeholder={t("payments.servicePeriodStart")}
                      aria-invalid={!!errors.service_period_start}
                    />
                  )}
                />
                {err(errors.service_period_start?.message)}
              </div>
              <div className="flex flex-col gap-2">
                <Label htmlFor="charge-service-end">{t("payments.servicePeriodEnd")}</Label>
                <Controller
                  control={control}
                  name="service_period_end"
                  render={({ field }) => (
                    <DatePicker
                      id="charge-service-end"
                      value={field.value}
                      onChange={(next) => field.onChange(next ?? "")}
                      placeholder={t("payments.servicePeriodEnd")}
                      aria-invalid={!!errors.service_period_end}
                    />
                  )}
                />
                {err(errors.service_period_end?.message)}
              </div>
            </div>
          ) : null}
          {kind === "cycle" ? (
            <p className="text-muted-foreground text-xs">
              {initialSubscription.permanent
                ? t("payments.periodPermanentHint")
                : t("payments.periodHint")}
            </p>
          ) : null}

          <div className="flex flex-col gap-2">
            <Label htmlFor="charge-txn">{t("payments.transactionId")}</Label>
            <Input id="charge-txn" {...register("transaction_id")} />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="charge-notes">{t("payments.notes")}</Label>
            <Textarea id="charge-notes" rows={2} {...register("notes")} />
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? t("payments.saving") : t("payments.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// RefundDialog records a refund against one charge. The refund inherits
// the charge's currency and exchange snapshot (v1.1).
export function RefundDialog({
  charge,
  subscription,
  onOpenChange,
}: {
  charge: Payment | null;
  subscription: Subscription;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const schema = useMemo(
    () =>
      z.object({
        amount: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
        paid_at: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
        transaction_id: z.string().optional(),
        notes: z.string().optional(),
      }),
    [t],
  );
  type RefundForm = z.infer<typeof schema>;

  const {
    register,
    handleSubmit,
    control,
    reset,
    formState: { errors },
  } = useForm<RefundForm>({
    resolver: zodResolver(schema),
    defaultValues: { paid_at: format(new Date(), "yyyy-MM-dd") },
  });

  const create = useMutation({
    mutationFn: async (values: RefundForm) => {
      const { data, error } = await api.POST("/payments/refunds", {
        body: {
          parent_payment_id: charge!.id,
          amount: values.amount,
          paid_at: values.paid_at,
          ...(values.transaction_id ? { transaction_id: values.transaction_id } : {}),
          ...(values.notes ? { notes: values.notes } : {}),
        },
      });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("toast.refundCreated"));
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      reset({
        paid_at: format(new Date(), "yyyy-MM-dd"),
        transaction_id: "",
        notes: "",
      });
      onOpenChange(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const err = (msg?: string) => (msg ? <p className="text-destructive text-sm">{msg}</p> : null);

  return (
    <Dialog open={!!charge} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("payments.newRefund")}</DialogTitle>
          <DialogDescription>
            {charge && (
              <>
                {t("payments.refundAgainst", {
                  amount: charge.amount,
                  currency: charge.currency,
                })}
              </>
            )}
          </DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => create.mutate(v))(e)}
        >
          <div className="flex flex-col gap-2">
            <Label>{t("payments.subscription")}</Label>
            <Select value={subscription.id} disabled>
              <SelectTrigger aria-label={t("payments.subscription")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={subscription.id}>{subscription.name}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-amount">{t("payments.refundAmount")}</Label>
              <Input
                id="refund-amount"
                inputMode="decimal"
                placeholder={t("payments.amountPlaceholder")}
                aria-invalid={!!errors.amount}
                {...register("amount")}
              />
              {err(errors.amount?.message)}
            </div>
            <div className="flex flex-col gap-2">
              <Label>{t("payments.currency")}</Label>
              <CurrencySelect
                value={charge?.currency ?? ""}
                disabled
                onValueChange={() => undefined}
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-original-paid-at">{t("payments.paidAt")}</Label>
              <DatePicker
                id="refund-original-paid-at"
                value={charge?.paid_at.slice(0, 10)}
                onChange={() => undefined}
                placeholder="—"
                disabled
                clearable={false}
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-period-start">{t("payments.periodStart")}</Label>
              <DatePicker
                id="refund-period-start"
                value={charge?.billing_period_start?.slice(0, 10) ?? ""}
                onChange={() => undefined}
                placeholder="—"
                disabled
                clearable={false}
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-period-end">{t("payments.periodEnd")}</Label>
              <DatePicker
                id="refund-period-end"
                value={charge?.billing_period_end?.slice(0, 10) ?? ""}
                onChange={() => undefined}
                placeholder="—"
                disabled
                clearable={false}
              />
            </div>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-paid-at">{t("payments.refundDate")}</Label>
              <Controller
                control={control}
                name="paid_at"
                render={({ field }) => (
                  <DatePicker
                    id="refund-paid-at"
                    value={field.value}
                    onChange={field.onChange}
                    placeholder={t("payments.refundDate")}
                    clearable={false}
                    aria-invalid={!!errors.paid_at}
                  />
                )}
              />
              {err(errors.paid_at?.message)}
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-txn">{t("payments.transactionId")}</Label>
              <Input id="refund-txn" {...register("transaction_id")} />
            </div>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="refund-notes">{t("payments.notes")}</Label>
            <Textarea id="refund-notes" rows={2} {...register("notes")} />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? t("payments.saving") : t("payments.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}


// EditDialog edits an existing bill. The linked subscription, currency and
// exchange snapshot are read-only; charges may correct the amount, while
// refunds keep the currency and exchange snapshot inherited from their
// parent charge.
export function EditDialog({
  payment,
  subscription,
  payments = [],
  onOpenChange,
}: {
  payment: Payment | null;
  subscription: Subscription;
  payments?: Payment[];
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const isRefund = payment?.record_type === "refund";
  const fallbackKind: BillingKind =
    payment?.billing_kind ??
    (payment?.billing_period_start && payment?.billing_period_end
      ? "cycle"
      : "one_time");
  const cycleOptions = useMemo(() => {
    const options = billingCycleOptions(subscription, payments, payment?.id);
    if (payment?.billing_kind === "adjustment") {
      const start = day(payment.billing_period_start);
      const end = day(payment.billing_period_end);
      if (start && end && !options.some((o) => o.start === start && o.end === end)) {
        options.push({ start, end });
      }
    }
    return sortCycles(options);
  }, [payment, payments, subscription]);

  const schema = useMemo(
    () =>
      z
        .object({
          amount: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
          paid_at: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
          notes: z.string().optional(),
          transaction_id: z.string().optional(),
          billing_kind: z.enum(["cycle", "adjustment", "one_time"]),
          billing_period_start: z.string().optional(),
          billing_period_end: z.string().optional(),
          service_period_start: z.string().optional(),
          service_period_end: z.string().optional(),
        })
        .superRefine((values, ctx) => {
          const start = (values.billing_period_start ?? "").trim();
          const end = (values.billing_period_end ?? "").trim();
          const serviceStart = (values.service_period_start ?? "").trim();
          const serviceEnd = (values.service_period_end ?? "").trim();
          if (values.billing_kind === "cycle" && (!start || !end)) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_start"],
              message: t("errors.billingPeriodRequired"),
            });
          } else if (start && end && start >= end) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_end"],
              message: t("errors.billingPeriodOrder"),
            });
          }
          if (values.billing_kind === "adjustment") {
            if (!start || !end) {
              ctx.addIssue({
                code: "custom",
                path: ["billing_period_start"],
                message: t("errors.billingPeriodRequired"),
              });
            }
            if (!serviceStart || !serviceEnd) {
              ctx.addIssue({
                code: "custom",
                path: ["service_period_start"],
                message: t("errors.servicePeriodPair"),
              });
            } else if (serviceStart >= serviceEnd) {
              ctx.addIssue({
                code: "custom",
                path: ["service_period_end"],
                message: t("errors.servicePeriodOrder"),
              });
            } else if (start && end && (serviceStart < start || serviceEnd > end)) {
              ctx.addIssue({
                code: "custom",
                path: ["service_period_start"],
                message: t("errors.servicePeriodRange"),
              });
            }
          }
        }),
    [t],
  );
  type EditForm = z.infer<typeof schema>;

  const {
    register,
    handleSubmit,
    control,
    getValues,
    reset,
    setValue,
    watch,
    formState: { errors },
  } = useForm<EditForm>({ resolver: zodResolver(schema) });
  const kind = watch("billing_kind") ?? fallbackKind;
  const periodStart = watch("billing_period_start");
  const periodEnd = watch("billing_period_end");

  useEffect(() => {
    if (payment) {
      reset({
        amount: payment.amount,
        paid_at: payment.paid_at.slice(0, 10),
        notes: payment.notes || undefined,
        transaction_id: payment.transaction_id || undefined,
        billing_kind: fallbackKind,
        billing_period_start: payment.billing_period_start?.slice(0, 10) ?? "",
        billing_period_end: payment.billing_period_end?.slice(0, 10) ?? "",
        service_period_start: payment.service_period_start?.slice(0, 10) ?? "",
        service_period_end: payment.service_period_end?.slice(0, 10) ?? "",
      });
    }
  }, [fallbackKind, payment, reset]);

  const setServiceDefaults = (cycle: BillingCycleOption) => {
    const defaults = defaultServiceDates(cycle);
    setValue("service_period_start", defaults.start, { shouldDirty: true });
    setValue("service_period_end", defaults.end, { shouldDirty: true });
  };

  const changeKind = (next: BillingKind) => {
    if (isRefund) return;
    const previousKind = getValues("billing_kind");
    const oldStart = getValues("billing_period_start") ?? "";
    const oldEnd = getValues("billing_period_end") ?? "";
    const oldServiceStart = getValues("service_period_start") ?? "";
    const oldServiceEnd = getValues("service_period_end") ?? "";
    setValue("billing_kind", next, { shouldDirty: true });
    if (next === "cycle") {
      setValue("service_period_start", "", { shouldDirty: true });
      setValue("service_period_end", "", { shouldDirty: true });
      if (!oldStart || !oldEnd) {
        const cycle = pickBaseCycle(cycleOptions, oldStart, oldEnd);
        if (cycle) {
          setValue("billing_period_start", cycle.start, { shouldDirty: true });
          setValue("billing_period_end", cycle.end, { shouldDirty: true });
        }
      }
      return;
    }
    if (next === "one_time") {
      setValue("billing_period_start", "", { shouldDirty: true });
      setValue("billing_period_end", "", { shouldDirty: true });
      setValue("service_period_start", "", { shouldDirty: true });
      setValue("service_period_end", "", { shouldDirty: true });
      return;
    }
    const cycle = pickBaseCycle(cycleOptions, oldStart, oldEnd);
    if (!cycle) return;
    setValue("billing_period_start", cycle.start, { shouldDirty: true });
    setValue("billing_period_end", cycle.end, { shouldDirty: true });
    if (
      previousKind !== "adjustment" &&
      isWithinCycle(oldStart, oldEnd, cycle) &&
      (oldStart !== cycle.start || oldEnd !== cycle.end)
    ) {
      setValue("service_period_start", oldStart, { shouldDirty: true });
      setValue("service_period_end", oldEnd, { shouldDirty: true });
    } else if (
      previousKind === "adjustment" &&
      isWithinCycle(oldServiceStart, oldServiceEnd, cycle)
    ) {
      setValue("service_period_start", oldServiceStart, { shouldDirty: true });
      setValue("service_period_end", oldServiceEnd, { shouldDirty: true });
    } else {
      setServiceDefaults(cycle);
    }
  };

  const selectBaseCycle = (key: string) => {
    if (isRefund) return;
    const [start, end] = key.split("|");
    if (!start || !end) return;
    const cycle = { start, end };
    setValue("billing_period_start", start, { shouldDirty: true });
    setValue("billing_period_end", end, { shouldDirty: true });
    const serviceStart = getValues("service_period_start") ?? "";
    const serviceEnd = getValues("service_period_end") ?? "";
    if (!isWithinCycle(serviceStart, serviceEnd, cycle)) {
      setServiceDefaults(cycle);
    }
  };

  const update = useMutation({
    mutationFn: async (values: EditForm) => {
      const body: Record<string, unknown> = {};
      body.amount = values.amount;
      body.paid_at = values.paid_at;
      if (values.notes !== undefined) body.notes = values.notes;
      if (values.transaction_id !== undefined) body.transaction_id = values.transaction_id;
      if (!isRefund) {
        body.billing_kind = values.billing_kind;
        body.billing_period_start =
          values.billing_kind === "one_time" ? "" : (values.billing_period_start ?? "");
        body.billing_period_end =
          values.billing_kind === "one_time" ? "" : (values.billing_period_end ?? "");
        body.service_period_start =
          values.billing_kind === "adjustment" ? (values.service_period_start ?? "") : "";
        body.service_period_end =
          values.billing_kind === "adjustment" ? (values.service_period_end ?? "") : "";
      }
      const { error } = await api.PATCH("/payments/{id}", {
        params: { path: { id: payment!.id } },
        body,
      });
      if (error) throw error;
    },
    onSuccess: () => {
      toast.success(t("toast.paymentSaved"));
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      onOpenChange(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <Dialog open={!!payment} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {payment?.record_type === "refund"
              ? t("payments.editRefundTitle")
              : t("payments.editTitle")}
          </DialogTitle>
          <DialogDescription>{t("payments.editDesc")}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => update.mutate(v))(e)}
        >

          <div className="flex flex-col gap-2">
            <Label>{t("payments.subscription")}</Label>
            <Select value={subscription.id} disabled>
              <SelectTrigger aria-label={t("payments.subscription")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={subscription.id}>{subscription.name}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex flex-col gap-2">
            <Label htmlFor="edit-billing-kind">{t("payments.billingKind")}</Label>
            <Select
              value={kind}
              disabled={isRefund}
              onValueChange={(value) => changeKind(value as BillingKind)}
            >
              <SelectTrigger id="edit-billing-kind" aria-label={t("payments.billingKind")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {BILLING_KINDS.map((option) => (
                  <SelectItem
                    key={option}
                    value={option}
                    disabled={option === "adjustment" && cycleOptions.length === 0}
                  >
                    {t(`payments.billingKinds.${option}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">
              {isRefund
                ? t("payments.refundBillingKindHint")
                : t(`payments.billingKindHints.${kind}`)}
            </p>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div className="flex flex-col gap-2">
              <Label htmlFor="edit-amount">{t("payments.amount")}</Label>
              <Input
                id="edit-amount"
                inputMode="decimal"
                placeholder={t("payments.amountPlaceholder")}
                aria-invalid={!!errors.amount}
                {...register("amount")}
              />
              {errors.amount?.message && (
                <p className="text-destructive text-sm">{errors.amount.message}</p>
              )}
            </div>
            <div className="flex flex-col gap-2">
              <Label>{t("payments.currency")}</Label>
              <CurrencySelect
                value={payment?.currency ?? ""}
                disabled
                onValueChange={() => undefined}
              />
            </div>
          </div>

          <div
            className={
              kind === "one_time"
                ? "grid grid-cols-1 gap-4"
                : "grid grid-cols-1 gap-4 sm:grid-cols-3"
            }
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor="edit-paid-at">
                {payment?.record_type === "refund"
                  ? t("payments.refundDate")
                  : t("payments.paidAt")}
              </Label>
              <Controller
                control={control}
                name="paid_at"
                render={({ field }) => (
                  <DatePicker
                    id="edit-paid-at"
                    value={field.value}
                    onChange={field.onChange}
                    placeholder={t("payments.paidAt")}
                    clearable={false}
                    aria-invalid={!!errors.paid_at}
                  />
                )}
              />
              {errors.paid_at?.message && (
                <p className="text-destructive text-sm">{errors.paid_at.message}</p>
              )}
            </div>
            {kind === "cycle" ? (
              <>
                <div className="flex flex-col gap-2">
                  <Label htmlFor="edit-period-start">{t("payments.periodStart")}</Label>
                  <Controller
                    control={control}
                    name="billing_period_start"
                    render={({ field }) => (
                      <DatePicker
                        id="edit-period-start"
                        value={field.value}
                        onChange={(next) => field.onChange(next ?? "")}
                        placeholder={t("payments.periodStart")}
                        disabled={isRefund}
                        aria-invalid={!!errors.billing_period_start}
                      />
                    )}
                  />
                  {errors.billing_period_start?.message && (
                    <p className="text-destructive text-sm">
                      {errors.billing_period_start.message}
                    </p>
                  )}
                </div>
                <div className="flex flex-col gap-2">
                  <Label htmlFor="edit-period-end">{t("payments.periodEnd")}</Label>
                  <Controller
                    control={control}
                    name="billing_period_end"
                    render={({ field }) => (
                      <DatePicker
                        id="edit-period-end"
                        value={field.value}
                        onChange={(next) => field.onChange(next ?? "")}
                        placeholder={t("payments.periodEnd")}
                        disabled={isRefund}
                        aria-invalid={!!errors.billing_period_end}
                      />
                    )}
                  />
                  {errors.billing_period_end?.message && (
                    <p className="text-destructive text-sm">
                      {errors.billing_period_end.message}
                    </p>
                  )}
                </div>
              </>
            ) : null}
            {kind === "adjustment" ? (
              <div className="flex flex-col gap-2 sm:col-span-2">
                <Label>{t("payments.billingCycle")}</Label>
                <Select
                  value={
                    periodStart && periodEnd ? `${periodStart}|${periodEnd}` : undefined
                  }
                  disabled={isRefund}
                  onValueChange={selectBaseCycle}
                >
                  <SelectTrigger aria-label={t("payments.billingCycle")}>
                    <SelectValue placeholder={t("payments.billingCyclePlaceholder")} />
                  </SelectTrigger>
                  <SelectContent>
                    {cycleOptions.map((cycle) => (
                      <SelectItem
                        key={`${cycle.start}|${cycle.end}`}
                        value={`${cycle.start}|${cycle.end}`}
                      >
                        {cycle.start} – {cycle.end}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {errors.billing_period_start?.message && (
                  <p className="text-destructive text-sm">
                    {errors.billing_period_start.message}
                  </p>
                )}
              </div>
            ) : null}
          </div>
          {kind === "adjustment" ? (
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-2">
                <Label htmlFor="edit-service-start">{t("payments.servicePeriodStart")}</Label>
                <Controller
                  control={control}
                  name="service_period_start"
                  render={({ field }) => (
                    <DatePicker
                      id="edit-service-start"
                      value={field.value}
                      onChange={(next) => field.onChange(next ?? "")}
                      placeholder={t("payments.servicePeriodStart")}
                      disabled={isRefund}
                      aria-invalid={!!errors.service_period_start}
                    />
                  )}
                />
                {errors.service_period_start?.message && (
                  <p className="text-destructive text-sm">
                    {errors.service_period_start.message}
                  </p>
                )}
              </div>
              <div className="flex flex-col gap-2">
                <Label htmlFor="edit-service-end">{t("payments.servicePeriodEnd")}</Label>
                <Controller
                  control={control}
                  name="service_period_end"
                  render={({ field }) => (
                    <DatePicker
                      id="edit-service-end"
                      value={field.value}
                      onChange={(next) => field.onChange(next ?? "")}
                      placeholder={t("payments.servicePeriodEnd")}
                      disabled={isRefund}
                      aria-invalid={!!errors.service_period_end}
                    />
                  )}
                />
                {errors.service_period_end?.message && (
                  <p className="text-destructive text-sm">
                    {errors.service_period_end.message}
                  </p>
                )}
              </div>
            </div>
          ) : null}
          <div className="flex flex-col gap-2">
            <Label htmlFor="edit-txn">{t("payments.transactionId")}</Label>
            <Input id="edit-txn" {...register("transaction_id")} />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="edit-notes">{t("payments.notes")}</Label>
            <Textarea id="edit-notes" rows={2} {...register("notes")} />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={update.isPending}>
              {update.isPending ? t("payments.saving") : t("payments.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
