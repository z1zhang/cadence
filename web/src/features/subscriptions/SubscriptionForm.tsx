import { useEffect, useMemo } from "react";
import { format } from "date-fns";
import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useTranslation } from "react-i18next";

import type { Subscription } from "@/lib/api-client";
import { useWorkspace } from "@/lib/currency";
import { CurrencySelect } from "@/components/data-display/CurrencySelect";
import { Button } from "@/components/ui/button";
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
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";

// Schema messages are translated (zod defaults leak English).
function buildSchema(t: (k: string) => string) {
  const decimalRe = /^\d+(\.\d+)?$/;
  const urlRe = /^https?:\/\/.+/;
  return z.object({
    name: z.string().min(1, t("errors.required")),
    amount: z.string().regex(decimalRe, t("errors.amountFormat")),
    currency: z.string().length(3, t("errors.currencyInvalid")),
    billing_interval: z.string().regex(/^[1-9]\d*$/, t("errors.intervalInvalid")),
    billing_unit: z.enum(["day", "week", "month", "year"]),
    start_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
    trial_end: z.string().optional(),
    auto_renew: z.boolean(),
    notes: z.string().optional(),
    website_url: z
      .string()
      .optional()
      .refine((v) => !v || urlRe.test(v), t("errors.urlFormat")),
    management_url: z
      .string()
      .optional()
      .refine((v) => !v || urlRe.test(v), t("errors.urlFormat")),
  });
}

export type SubscriptionFormValues = z.infer<ReturnType<typeof buildSchema>>;

const units = ["day", "week", "month", "year"] as const;

/** Shared create/edit subscription form (plan §9.3 SubscriptionForm). */
export function SubscriptionForm({
  initial,
  submitting,
  submitLabel,
  cancelLabel,
  onSubmit,
  onCancel,
}: {
  /** Present in edit mode; pre-fills every field. */
  initial?: Subscription;
  submitting?: boolean;
  submitLabel: string;
  cancelLabel: string;
  onSubmit: (values: SubscriptionFormValues) => void;
  onCancel?: () => void;
}) {
  const { t } = useTranslation();
  const { data: ws } = useWorkspace();

  const formSchema = useMemo(() => buildSchema(t), [t]);

  const {
    register,
    handleSubmit,
    control,
    setValue,
    formState: { errors },
  } = useForm<SubscriptionFormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: initial
      ? {
          name: initial.name,
          amount: initial.amount,
          currency: initial.currency,
          billing_interval: String(initial.billing_interval),
          billing_unit: initial.billing_unit as SubscriptionFormValues["billing_unit"],
          start_date: initial.start_date.slice(0, 10),
          trial_end: initial.trial_end?.slice(0, 10),
          auto_renew: initial.auto_renew,
          notes: initial.notes || undefined,
          website_url: initial.website_url || undefined,
          management_url: initial.management_url || undefined,
        }
      : {
          billing_interval: "1",
          billing_unit: "month",
          auto_renew: true,
          currency: "",
          start_date: format(new Date(), "yyyy-MM-dd"),
        },
  });

  // Default the currency to the workspace base currency once known
  // (create mode only; edit keeps the stored currency).
  useEffect(() => {
    if (initial) return;
    const base = ws?.workspace.base_currency;
    if (base) setValue("currency", base);
  }, [initial, ws?.workspace.base_currency, setValue]);

  const err = (msg?: string) => (msg ? <p className="text-destructive text-sm">{msg}</p> : null);

  return (
    <form className="flex flex-col gap-5" onSubmit={(e) => void handleSubmit(onSubmit)(e)}>
      <div className="flex flex-col gap-2">
        <Label htmlFor="name">{t("subscriptionForm.name")}</Label>
        <Input
          id="name"
          placeholder={t("subscriptionForm.namePlaceholder")}
          aria-invalid={!!errors.name}
          {...register("name")}
        />
        {err(errors.name?.message)}
      </div>

      <div className="grid grid-cols-2 gap-4">
        <div className="flex flex-col gap-2">
          <Label htmlFor="amount">{t("subscriptionForm.amount")}</Label>
          <Input
            id="amount"
            inputMode="decimal"
            placeholder={t("subscriptionForm.amountPlaceholder")}
            aria-invalid={!!errors.amount}
            {...register("amount")}
          />
          {err(errors.amount?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label>{t("subscriptionForm.currency")}</Label>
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

      <div className="grid grid-cols-2 gap-4">
        <div className="flex flex-col gap-2">
          <Label htmlFor="billing_interval">{t("subscriptionForm.billingInterval")}</Label>
          <Input
            id="billing_interval"
            type="number"
            min={1}
            aria-invalid={!!errors.billing_interval}
            {...register("billing_interval")}
          />
          {err(errors.billing_interval?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label>{t("subscriptionForm.billingUnit")}</Label>
          <Controller
            control={control}
            name="billing_unit"
            render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger aria-invalid={!!errors.billing_unit}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {units.map((u) => (
                    <SelectItem key={u} value={u}>
                      {t(`cycle.${u}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <div className="flex flex-col gap-2">
          <Label>{t("subscriptionForm.startDate")}</Label>
          <Controller
            control={control}
            name="start_date"
            render={({ field }) => (
              <DatePicker
                value={field.value}
                onChange={field.onChange}
                placeholder={t("subscriptionForm.startDate")}
                clearable={false}
                aria-invalid={!!errors.start_date}
              />
            )}
          />
          {err(errors.start_date?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label>{t("subscriptionForm.trialEnd")}</Label>
          <Controller
            control={control}
            name="trial_end"
            render={({ field }) => (
              <DatePicker
                value={field.value}
                onChange={field.onChange}
                placeholder={t("subscriptionForm.trialEnd")}
              />
            )}
          />
        </div>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <div className="flex flex-col gap-2">
          <Label htmlFor="website_url">{t("subscriptionForm.website")}</Label>
          <Input
            id="website_url"
            placeholder="https://…"
            aria-invalid={!!errors.website_url}
            {...register("website_url")}
          />
          {err(errors.website_url?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor="management_url">{t("subscriptionForm.management")}</Label>
          <Input
            id="management_url"
            placeholder="https://…"
            aria-invalid={!!errors.management_url}
            {...register("management_url")}
          />
          {err(errors.management_url?.message)}
        </div>
      </div>

      <Controller
        control={control}
        name="auto_renew"
        render={({ field }) => (
          <label className="flex cursor-pointer items-center justify-between rounded-md border p-3">
            <span className="text-sm font-medium">{t("subscriptionForm.autoRenew")}</span>
            <Switch checked={field.value} onCheckedChange={field.onChange} />
          </label>
        )}
      />

      <div className="flex flex-col gap-2">
        <Label htmlFor="notes">{t("subscriptionForm.notes")}</Label>
        <Textarea
          id="notes"
          placeholder={t("subscriptionForm.notesPlaceholder")}
          rows={3}
          {...register("notes")}
        />
      </div>

      <div className="mt-1 flex gap-2">
        <Button type="submit" disabled={submitting}>
          {submitLabel}
        </Button>
        {onCancel && (
          <Button type="button" variant="outline" onClick={onCancel}>
            {cancelLabel}
          </Button>
        )}
      </div>
    </form>
  );
}
