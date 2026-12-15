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
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  initialSubscription: InitialChargeSubscription;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const schema = useMemo(
    () =>
      z
        .object({
          amount: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
          paid_at: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
          billing_period_start: z.string().optional(),
          billing_period_end: z.string().optional(),
          transaction_id: z.string().optional(),
          notes: z.string().optional(),
        })
        .superRefine((values, ctx) => {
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
    [t],
  );
  type ChargeForm = z.infer<typeof schema>;

  const {
    register,
    handleSubmit,
    control,
    reset,
    formState: { errors },
  } = useForm<ChargeForm>({
    resolver: zodResolver(schema),
    defaultValues: {
      paid_at: format(new Date(), "yyyy-MM-dd"),
      amount: initialSubscription.amount,
      ...(!initialSubscription.permanent && initialSubscription.current_period_end
        ? {
            billing_period_start: initialSubscription.current_period_start.slice(0, 10),
            billing_period_end: initialSubscription.current_period_end.slice(0, 10),
          }
        : {}),
    },
  });

  const create = useMutation({
    mutationFn: async (values: ChargeForm) => {
      const body: {
        amount: string;
        currency: string;
        paid_at: string;
        subscription_id: string;
        transaction_id?: string;
        notes?: string;
        billing_period_start?: string;
        billing_period_end?: string;
      } = {
        amount: values.amount,
        currency: initialSubscription.currency,
        paid_at: values.paid_at,
        subscription_id: initialSubscription.id,
      };
      if (values.transaction_id) body.transaction_id = values.transaction_id;
      if (values.notes) body.notes = values.notes;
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
        amount: initialSubscription.amount,
        billing_period_start: "",
        billing_period_end: "",
        transaction_id: "",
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
                    disabled={initialSubscription.permanent}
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
                    disabled={initialSubscription.permanent}
                    aria-invalid={!!errors.billing_period_end}
                  />
                )}
              />
              {err(errors.billing_period_end?.message)}
            </div>
          </div>
          <p className="text-muted-foreground text-xs">
            {initialSubscription.permanent
              ? t("payments.periodPermanentHint")
              : t("payments.periodHint")}
          </p>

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
  onOpenChange,
}: {
  payment: Payment | null;
  subscription: Subscription;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const schema = useMemo(
    () =>
      z
        .object({
          amount: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
          paid_at: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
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
        amount: payment.amount,
        paid_at: payment.paid_at.slice(0, 10),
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
      body.amount = values.amount;
      body.paid_at = values.paid_at;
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

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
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
