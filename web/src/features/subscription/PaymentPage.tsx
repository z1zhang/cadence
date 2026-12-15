import { useEffect, useMemo, useState } from "react";
import { format } from "date-fns";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { useSearchParams } from "react-router";
import { PencilIcon, ReceiptTextIcon, RotateCcwIcon, Trash2Icon, XIcon } from "lucide-react";
import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import { api, errorText, type Payment } from "@/lib/api-client";
import { usePagination } from "@/hooks/use-pagination";
import { useWorkspace } from "@/lib/currency";
import { CurrencySelect } from "@/components/data-display/CurrencySelect";
import { MoneyDisplay } from "@/components/data-display/money";
import { Pagination } from "@/components/data-display/Pagination";
import { TableSkeleton } from "@/components/data-display/TableSkeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { EmptyState } from "@/components/feedback/EmptyState";
import { ErrorState } from "@/components/feedback/ErrorState";
import { Badge } from "@/components/ui/badge";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TableStickyCell,
  TableActionCell,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";

// ---------- dialogs ----------

export type InitialChargeSubscription = {
  id: string;
  name: string;
  amount: string;
  currency: string;
  permanent: boolean;
  current_period_start: string;
  current_period_end?: string | null;
};

// ChargeDialog records a new charge. The exchange rate field only
// appears (and is required) when the currency differs from the
// workspace base currency.
export function ChargeDialog({
  open,
  onOpenChange,
  initialSubscription,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  initialSubscription?: InitialChargeSubscription;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { data: ws } = useWorkspace();
  const base = ws?.workspace.base_currency;
  const subsQuery = useQuery({
    queryKey: ["subscriptions", "picker"],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions", {
        params: { query: { sort_by: "name", page_size: 100 } },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });
  const subscriptions = subsQuery.data?.subscriptions ?? [];
  const subscriptionOptions =
    initialSubscription && !subscriptions.some((s) => s.id === initialSubscription.id)
      ? [initialSubscription, ...subscriptions]
      : subscriptions;

  const schema = useMemo(
    () =>
      z
        .object({
          subscription_id: z.string().optional(),
          amount: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
          currency: z.string().length(3, t("errors.currencyInvalid")),
          exchange_rate: z.string().optional(),
          paid_at: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
          billing_period_start: z.string().optional(),
          billing_period_end: z.string().optional(),
          notes: z.string().optional(),
        })
        // A foreign-currency charge needs the rate the backend will freeze
        // into the snapshot; the form says "required", so it must enforce it.
        .superRefine((values, ctx) => {
          if (base && values.currency && values.currency !== base) {
            const raw = (values.exchange_rate ?? "").trim();
            if (raw === "") {
              ctx.addIssue({
                code: "custom",
                path: ["exchange_rate"],
                message: t("errors.required"),
              });
            } else if (!/^\d+(\.\d+)?$/.test(raw) || Number(raw) <= 0) {
              ctx.addIssue({
                code: "custom",
                path: ["exchange_rate"],
                message: t("errors.rateFormat"),
              });
            }
          }
          const periodStart = (values.billing_period_start ?? "").trim();
          const periodEnd = (values.billing_period_end ?? "").trim();
          if (!!periodStart !== !!periodEnd) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_end"],
              message: t("payments.periodPair"),
            });
          } else if (periodStart && periodEnd && periodStart >= periodEnd) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_end"],
              message: t("payments.periodOrder"),
            });
          }
        }),
    [t, base],
  );
  type ChargeForm = z.infer<typeof schema>;

  const {
    register,
    handleSubmit,
    control,
    watch,
    setValue,
    getValues,
    reset,
    formState: { errors },
  } = useForm<ChargeForm>({
    resolver: zodResolver(schema),
    defaultValues: {
      paid_at: format(new Date(), "yyyy-MM-dd"),
      currency: initialSubscription?.currency ?? base ?? "",
      subscription_id: initialSubscription?.id ?? "",
      amount: initialSubscription?.amount ?? "",
      ...(initialSubscription &&
      !initialSubscription.permanent &&
      initialSubscription.current_period_end
        ? {
            billing_period_start: initialSubscription.current_period_start.slice(0, 10),
            billing_period_end: initialSubscription.current_period_end.slice(0, 10),
          }
        : {}),
    },
  });

  const currency = watch("currency");
  const paidAt = watch("paid_at");
  const subscriptionId = watch("subscription_id");
  const selectedSubscription = subscriptionOptions.find((s) => s.id === subscriptionId);
  const selectedIsPermanent =
    selectedSubscription?.permanent ??
    (initialSubscription && subscriptionId === initialSubscription.id
      ? initialSubscription.permanent
      : false);
  const needsRate = !!base && !!currency && currency !== base;

  useEffect(() => {
    if (base && !getValues("currency")) {
      setValue("currency", base);
    }
  }, [base, getValues, setValue]);

  // Prefill with the rate that was in force on the payment date, not
  // today's — backfilled history would otherwise freeze the wrong value.
  const rateQuery = useQuery({
    queryKey: ["rate-as-of", currency, paidAt],
    enabled: needsRate && /^\d{4}-\d{2}-\d{2}$/.test(paidAt ?? ""),
    queryFn: async () => {
      const { data, error, response } = await api.GET("/exchange-rates/rate", {
        params: { query: { quote: currency, on: paidAt } },
      });
      if (response.status === 404) return null;
      if (error) throw error;
      return data;
    },
  });

  useEffect(() => {
    if (!needsRate) return;
    if (rateQuery.data?.rate) {
      setValue("exchange_rate", rateQuery.data.rate.rate);
    } else if (rateQuery.isSuccess) {
      // No rate on or before that date: let the user type the historical
      // one instead of silently using today's.
      setValue("exchange_rate", "");
    }
  }, [needsRate, rateQuery.data, rateQuery.isSuccess, setValue]);

  const create = useMutation({
    mutationFn: async (values: ChargeForm) => {
      const body: {
        amount: string;
        currency: string;
        paid_at: string;
        subscription_id?: string;
        notes?: string;
        exchange_rate?: string;
        billing_period_start?: string;
        billing_period_end?: string;
      } = {
        amount: values.amount,
        currency: values.currency,
        paid_at: values.paid_at,
      };
      if (values.subscription_id) body.subscription_id = values.subscription_id;
      if (values.notes) body.notes = values.notes;
      if (needsRate && values.exchange_rate) body.exchange_rate = values.exchange_rate;
      if (values.billing_period_start && values.billing_period_end) {
        body.billing_period_start = values.billing_period_start;
        body.billing_period_end = values.billing_period_end;
      }
      const { data, error } = await api.POST("/payments", { body });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("toast.paymentCreated"));
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      reset({
        paid_at: format(new Date(), "yyyy-MM-dd"),
        currency: base ?? "",
        subscription_id: "",
        amount: "",
        exchange_rate: "",
        billing_period_start: "",
        billing_period_end: "",
        notes: "",
      });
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
            <Controller
              control={control}
              name="subscription_id"
              render={({ field }) => (
                <Select
                  value={field.value ?? ""}
                  onValueChange={(id) => {
                    field.onChange(id);
                    const sub = subscriptionOptions.find((x) => x.id === id);
                    if (!sub || sub.permanent || !sub.current_period_end) {
                      setValue("billing_period_start", "");
                      setValue("billing_period_end", "");
                    } else {
                      setValue("billing_period_start", sub.current_period_start.slice(0, 10));
                      setValue("billing_period_end", sub.current_period_end.slice(0, 10));
                    }
                  }}
                >
                  <SelectTrigger>
                    <SelectValue placeholder={t("payments.noSubscription")} />
                  </SelectTrigger>
                  <SelectContent>
                    {subscriptionOptions.map((s) => (
                      <SelectItem key={s.id} value={s.id}>
                        {s.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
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
              <Controller
                control={control}
                name="currency"
                render={({ field }) => (
                  <CurrencySelect
                    value={field.value}
                    onValueChange={field.onChange}
                    aria-invalid={!!errors.currency}
                  />
                )}
              />
              {err(errors.currency?.message)}
            </div>
          </div>

          {needsRate && (
            <div className="flex flex-col gap-2">
              <Label htmlFor="charge-rate">
                {t("payments.exchangeRate", { base: base ?? "" })}
              </Label>
              <Input
                id="charge-rate"
                inputMode="decimal"
                placeholder="7.25"
                aria-invalid={!!errors.exchange_rate}
                {...register("exchange_rate")}
              />
              <p className="text-muted-foreground text-xs">
                {rateQuery.data?.rate
                  ? t("payments.rateFromHistory", { date: rateQuery.data.rate.rate_date })
                  : rateQuery.isSuccess
                    ? t("payments.rateMissing")
                    : t("payments.exchangeRateHint")}
              </p>
              {err(errors.exchange_rate?.message)}
            </div>
          )}

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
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
                    disabled={selectedIsPermanent}
                    aria-invalid={!!errors.billing_period_end}
                  />
                )}
              />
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
                    disabled={selectedIsPermanent}
                    aria-invalid={!!errors.billing_period_end}
                  />
                )}
              />
              {err(errors.billing_period_end?.message)}
            </div>
          </div>
          <p className="text-muted-foreground text-xs">
            {selectedIsPermanent
              ? t("payments.periodPermanentHint")
              : t("payments.periodHint")}
          </p>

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
function RefundDialog({
  charge,
  onOpenChange,
}: {
  charge: Payment | null;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const schema = useMemo(
    () =>
      z.object({
        amount: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
        paid_at: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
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
      reset({ paid_at: format(new Date(), "yyyy-MM-dd") });
      onOpenChange(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const err = (msg?: string) => (msg ? <p className="text-destructive text-sm">{msg}</p> : null);

  return (
    <Dialog open={!!charge} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-md">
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
          <div className="grid grid-cols-2 gap-4">
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-amount">{t("payments.amount")}</Label>
              {/* The refund inherits the charge's currency; show it so the
                  amount is never ambiguous. */}
              <div className="relative">
                <Input
                  id="refund-amount"
                  inputMode="decimal"
                  placeholder={t("payments.amountPlaceholder")}
                  className="pr-14"
                  aria-invalid={!!errors.amount}
                  {...register("amount")}
                />
                <span className="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center text-xs font-medium">
                  {charge?.currency}
                </span>
              </div>
              {err(errors.amount?.message)}
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="refund-paid-at">{t("payments.paidAt")}</Label>
              <Controller
                control={control}
                name="paid_at"
                render={({ field }) => (
                  <DatePicker
                    id="refund-paid-at"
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


// EditDialog patches ONLY non-financial metadata (v1.1: the financial
// core is immutable — void and re-record to fix amounts).
function EditDialog({
  payment,
  onOpenChange,
}: {
  payment: Payment | null;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const schema = useMemo(
    () =>
      z
        .object({
          notes: z.string().optional(),
          transaction_id: z.string().optional(),
          billing_period_start: z.string().optional(),
          billing_period_end: z.string().optional(),
        })
        .superRefine((values, ctx) => {
          const start = (values.billing_period_start ?? "").trim();
          const end = (values.billing_period_end ?? "").trim();
          if (!!start !== !!end) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_end"],
              message: t("payments.periodPair"),
            });
          } else if (start && end && start >= end) {
            ctx.addIssue({
              code: "custom",
              path: ["billing_period_end"],
              message: t("payments.periodOrder"),
            });
          }
        }),
    [t],
  );
  type EditForm = z.infer<typeof schema>;

  const {
    register,
    handleSubmit,
    control,
    reset,
    formState: { errors },
  } = useForm<EditForm>({ resolver: zodResolver(schema) });

  useEffect(() => {
    if (payment) {
      reset({
        notes: payment.notes || undefined,
        transaction_id: payment.transaction_id || undefined,
        billing_period_start: payment.billing_period_start?.slice(0, 10) ?? "",
        billing_period_end: payment.billing_period_end?.slice(0, 10) ?? "",
      });
    }
  }, [payment, reset]);

  const update = useMutation({
    mutationFn: async (values: EditForm) => {
      const body: Record<string, unknown> = {};
      if (values.notes !== undefined) body.notes = values.notes;
      if (values.transaction_id !== undefined) body.transaction_id = values.transaction_id;
      body.billing_period_start = values.billing_period_start ?? "";
      body.billing_period_end = values.billing_period_end ?? "";
      const { error } = await api.PATCH("/payments/{id}", {
        params: { path: { id: payment!.id } },
        body,
      });
      if (error) throw error;
    },
    onSuccess: () => {
      toast.success(t("toast.paymentSaved"));
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      onOpenChange(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <Dialog open={!!payment} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("payments.editTitle")}</DialogTitle>
          <DialogDescription>{t("payments.editDesc")}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => update.mutate(v))(e)}
        >

          <div className="flex flex-col gap-2">
            <Label htmlFor="edit-txn">{t("payments.transactionId")}</Label>
            <Input id="edit-txn" {...register("transaction_id")} />
          </div>
          <div className="grid grid-cols-2 gap-4">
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
                  />
                )}
              />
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
                    aria-invalid={!!errors.billing_period_end}
                  />
                )}
              />
              {errors.billing_period_end?.message && (
                <p className="text-destructive text-sm">{errors.billing_period_end.message}</p>
              )}
            </div>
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

// ---------- page ----------

export function PaymentPage({ onRecordCharge }: { onRecordCharge: () => void }) {
  const { t } = useTranslation();
  const { page, pageSize, setPage, setPageSize } = usePagination();
  const [recordType, setRecordType] = useState<string>("");
  const [params, setParams] = useSearchParams();
  // Deep link from the subscription detail dialog: ?subscription=<id>.
  const subscriptionFilter = params.get("subscription");
  const [refundTarget, setRefundTarget] = useState<Payment | null>(null);
  const [voidTarget, setVoidTarget] = useState<Payment | null>(null);
  const [editTarget, setEditTarget] = useState<Payment | null>(null);

  const { data, isPending, isError, error, refetch } = useQuery({
    queryKey: ["payments", page, pageSize, recordType, subscriptionFilter],
    queryFn: async () => {
      const { data, error } = await api.GET("/payments", {
        params: {
          query: {
            page,
            page_size: pageSize,
            ...(recordType ? { record_type: recordType as "charge" | "refund" } : {}),
            ...(subscriptionFilter ? { subscription_id: subscriptionFilter } : {}),
          },
        },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  // Subscription picker + name lookup for the table.
  const subsQuery = useQuery({
    queryKey: ["subscriptions", "picker"],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions", {
        params: { query: { sort_by: "name", page_size: 100 } },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });
  const subs = subsQuery.data?.subscriptions ?? [];
  const subName = useMemo(
    () => new Map(subs.map((s) => [s.id, s.name])),
    [subs],
  );

  const queryClient = useQueryClient();

  const voidPayment = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/payments/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      toast.success(t("toast.paymentVoided"));
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      setVoidTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const payments = data?.payments ?? [];
  const total = data?.total ?? 0;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-end gap-2">
        {subscriptionFilter ? (
          <Badge variant="muted" className="gap-1.5 py-1">
            {t("payments.filteredBySubscription", {
              name: subName.get(subscriptionFilter) ?? t("payments.unknownSubscription"),
            })}
            <button
              type="button"
              aria-label={t("payments.clearFilter")}
              className="hover:text-foreground"
              onClick={() => {
                const next = new URLSearchParams(params);
                next.delete("subscription");
                setParams(next, { replace: true });
                setPage(1);
              }}
            >
              <XIcon className="size-3.5" />
            </button>
          </Badge>
        ) : null}
        <Select value={recordType || "all"} onValueChange={(v) => { setPage(1); setRecordType(v === "all" ? "" : v); }}>
          <SelectTrigger className="w-40" aria-label={t("payments.type")}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t("payments.allTypes")}</SelectItem>
            <SelectItem value="charge">{t("payments.charge")}</SelectItem>
            <SelectItem value="refund">{t("payments.refund")}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div className="overflow-hidden rounded-lg border">
        {isPending ? (
          <TableSkeleton cols={6} />
        ) : isError ? (
          <ErrorState
            message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
            onRetry={() => void refetch()}
          />
        ) : payments.length === 0 ? (
          <EmptyState
            icon={<ReceiptTextIcon />}
            title={recordType ? t("payments.noMatches") : t("payments.empty")}
            bordered={false}
            action={
              <Button variant="outline" size="sm" onClick={onRecordCharge}>
                {t("payments.newCharge")}
              </Button>
            }
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow data-head="true">
                <TableStickyCell corner="tl">
                  {t("payments.columns.type")}
                </TableStickyCell>
                <TableHead>{t("payments.columns.subscription")}</TableHead>
                <TableHead className="text-right">{t("payments.columns.amount")}</TableHead>
                <TableHead>{t("payments.columns.paidAt")}</TableHead>
                <TableHead>{t("payments.columns.period")}</TableHead>
                <TableActionCell corner="tr">{t("payments.columns.actions")}</TableActionCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {payments.map((p, i) => {
                const refund = p.record_type === "refund";
                return (
                  <TableRow key={p.id}>
                    <TableStickyCell corner={i === payments.length - 1 ? "bl" : undefined}>
                      <Badge variant={refund ? "warning" : "success"}>
                        {t(`payments.${p.record_type}`)}
                      </Badge>
                    </TableStickyCell>
                    <TableCell className="text-muted-foreground">
                      {p.subscription_id
                        ? (subName.get(p.subscription_id) ?? "—")
                        : t("payments.noSubscription")}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {refund ? (
                        <span className="text-muted-foreground">
                          <MoneyDisplay amount={`-${p.amount}`} currency={p.currency} />
                        </span>
                      ) : (
                        <MoneyDisplay amount={p.amount} currency={p.currency} />
                      )}
                    </TableCell>
                    <TableCell className="text-muted-foreground">
                      {p.paid_at.slice(0, 10)}
                    </TableCell>
                    <TableCell className="text-muted-foreground whitespace-nowrap text-xs">
                      {p.billing_period_start && p.billing_period_end ? (
                        <>
                          {p.billing_period_start.slice(0, 10)} →{" "}
                          {p.billing_period_end.slice(0, 10)}
                        </>
                      ) : (
                        "—"
                      )}
                    </TableCell>
                    <TableActionCell corner={i === payments.length - 1 ? "br" : undefined}>
                      <div className="flex justify-end gap-1">
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={t("payments.edit")}
                              onClick={() => setEditTarget(p)}
                            >
                              <PencilIcon className="size-4" />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t("payments.edit")}</TooltipContent>
                        </Tooltip>
                        {!refund && (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                aria-label={t("payments.newRefund")}
                                onClick={() => setRefundTarget(p)}
                              >
                                <RotateCcwIcon className="size-4" />
                              </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t("payments.newRefund")}</TooltipContent>
                          </Tooltip>
                        )}
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              variant="destructive-ghost"
                              size="icon-sm"
                              aria-label={t("payments.void")}
                              disabled={voidPayment.isPending}
                              onClick={() => setVoidTarget(p)}
                            >
                              <Trash2Icon />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t("payments.void")}</TooltipContent>
                        </Tooltip>
                      </div>
                    </TableActionCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </div>

      {total > 0 && (
        <Pagination
          page={page}
          pageSize={pageSize}
          total={total}
          onPage={setPage}
          onPageSize={(s) => {
            setPageSize(s);
            setPage(1);
          }}
        />
      )}

      <RefundDialog charge={refundTarget} onOpenChange={(open) => !open && setRefundTarget(null)} />

      <EditDialog
        payment={editTarget}
        onOpenChange={(open) => !open && setEditTarget(null)}
      />

      <ConfirmDialog
        open={!!voidTarget}
        onOpenChange={(open) => !open && setVoidTarget(null)}
        title={t("payments.voidConfirm", {
          amount: voidTarget?.amount ?? "",
          currency: voidTarget?.currency ?? "",
        })}
        description={t("payments.voidHint")}
        confirmLabel={t("payments.void")}
        destructive
        onConfirm={() => voidTarget && voidPayment.mutate(voidTarget.id)}
      />
    </div>
  );
}

export const Component = PaymentPage;
