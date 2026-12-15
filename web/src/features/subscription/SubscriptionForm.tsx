import { Fragment, useEffect, useMemo } from "react";
import { addDays, format } from "date-fns";
import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useTranslation } from "react-i18next";

import type { Subscription } from "@/lib/api-client";
import { dictionaryTree, useDictionary } from "@/hooks/use-dictionary";
import { useWorkspace } from "@/lib/currency";
import { CurrencySelect } from "@/components/data-display/CurrencySelect";
import { CategoryIcon } from "@/components/data-display/CategoryIcon";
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
import { LogoPicker } from "@/components/data-display/LogoPicker";
import { TagPicker } from "@/components/data-display/TagPicker";

// Radix Select forbids an empty-string item value, so "no category"
// travels through the form as this sentinel and maps to "" on submit.
const NO_CATEGORY = "__none__";

// Schema messages are translated (zod defaults leak English).
function buildSchema(
  t: (k: string, opts?: Record<string, unknown>) => string,
  periodStart?: string,
) {
  const decimalRe = /^\d+(\.\d+)?$/;
  const urlRe = /^https?:\/\/.+/;
  return z.object({
    name: z.string().min(1, t("errors.required")),
    category_id: z.string().optional(),
    logo_url: z.string().optional(),
    logo_provider: z.string().optional(),
    logo_slug: z.string().optional(),
    amount: z.string().regex(decimalRe, t("errors.amountFormat")),
    currency: z.string().length(3, t("errors.currencyInvalid")),
    billing_interval: z.string().regex(/^[1-9]\d*$/, t("errors.intervalInvalid")),
    billing_unit: z.enum(["day", "week", "month", "year"]),
    start_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
    next_billing_date: z.string().optional(),
    record_payment: z.boolean().optional(),
    trial_end: z.string().optional(),
    auto_renew: z.boolean(),
    permanent: z.boolean(),
    notes: z.string().optional(),
    tags: z.array(z.string()).optional(),
    website_url: z
      .string()
      .optional()
      .refine((v) => !v || urlRe.test(v), t("errors.urlFormat")),
    management_url: z
      .string()
      .optional()
      .refine((v) => !v || urlRe.test(v), t("errors.urlFormat")),
  })
    // A renewal must land after the period that is currently running, or
    // the period would be empty. Checked here so the error shows inline
    // instead of surfacing as a toast from the API.
    .refine(
      (v) => !periodStart || !v.next_billing_date || v.next_billing_date > periodStart,
      {
        path: ["next_billing_date"],
        message: periodStart
          ? t("subscriptionForm.nextRenewalTooEarly", { date: periodStart })
          : undefined,
      },
    );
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
  const { data: dictionary = [] } = useDictionary();
  const tree = useMemo(
    () => dictionaryTree(dictionary.filter((item) => item.kind === "subscription_category")),
    [dictionary],
  );

  const periodStart = initial?.current_period_start.slice(0, 10);
  const formSchema = useMemo(() => buildSchema(t, periodStart), [t, periodStart]);

  const {
    register,
    handleSubmit,
    control,
    setValue,
    watch,
    formState: { errors },
  } = useForm<SubscriptionFormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: initial
      ? {
          name: initial.name,
          category_id: initial.category_id ?? "",
          logo_url: initial.logo_url ?? undefined,
          logo_provider: initial.logo_provider ?? undefined,
          logo_slug: initial.logo_slug ?? undefined,
          amount: initial.amount,
          currency: initial.currency,
          billing_interval: String(initial.billing_interval),
          billing_unit: initial.billing_unit as SubscriptionFormValues["billing_unit"],
          start_date: initial.start_date.slice(0, 10),
          next_billing_date: (initial.next_billing_date ?? initial.current_period_end)?.slice(0, 10),
          trial_end: initial.trial_end?.slice(0, 10),
          auto_renew: initial.auto_renew,
          permanent: initial.permanent,
          notes: initial.notes || undefined,
          tags: initial.tags ?? [],
          website_url: initial.website_url || undefined,
          management_url: initial.management_url || undefined,
        }
      : {
          billing_interval: "1",
          billing_unit: "month",
          auto_renew: true,
          permanent: false,
          currency: "",
          category_id: "",
          record_payment: true,
          start_date: format(new Date(), "yyyy-MM-dd"),
          tags: [],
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

  const logoUrl = watch("logo_url");
  const permanent = watch("permanent");

  return (
    <form className="flex flex-col gap-5" onSubmit={(e) => void handleSubmit(onSubmit)(e)}>
      {/* Icon owns a full row: preview, icon search and a local upload. */}
      <LogoPicker
        value={logoUrl || undefined}
        onChange={(selection) => {
          setValue("logo_url", selection?.logo_url ?? "", { shouldDirty: true });
          setValue("logo_provider", selection?.logo_provider ?? "", { shouldDirty: true });
          setValue("logo_slug", selection?.logo_slug ?? "", { shouldDirty: true });
        }}
      />

      {/* Name takes the remaining width; category stays deliberately narrow. */}
      <div className="flex items-end gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <Label htmlFor="name">{t("subscriptionForm.name")}</Label>
          <Input
            id="name"
            placeholder={t("subscriptionForm.namePlaceholder")}
            aria-invalid={!!errors.name}
            {...register("name")}
          />
          {err(errors.name?.message)}
        </div>
        <div className="flex w-44 shrink-0 flex-col gap-2">
          <Label>{t("subscriptionForm.category")}</Label>
          <Controller
            control={control}
            name="category_id"
            render={({ field }) => (
              <Select
                value={field.value || NO_CATEGORY}
                onValueChange={(v) => field.onChange(v === NO_CATEGORY ? "" : v)}
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_CATEGORY}>{t("subscriptionForm.noCategory")}</SelectItem>
                  {/* Parent first, then its children indented: the indent
                      itself conveys the hierarchy, so no "overall" label. */}
                  {tree.map((parent) => (
                    <Fragment key={parent.id}>
                      <SelectItem value={parent.id}>
                        <span className="flex items-center gap-2">
                          <CategoryIcon name={parent.icon} className="size-4" />
                          {parent.name}
                        </span>
                      </SelectItem>
                      {parent.children.map((child) => (
                        <SelectItem key={child.id} value={child.id} className="pl-8">
                          <span className="flex items-center gap-2">
                            <CategoryIcon name={child.icon} className="size-4" />
                            {child.name}
                          </span>
                        </SelectItem>
                      ))}
                    </Fragment>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
        <div className="flex shrink-0 flex-col gap-2">
          <Label>{t("subscriptionForm.permanent")}</Label>
          <div className="flex h-9 items-center">
            <Controller
              control={control}
              name="permanent"
              render={({ field }) => (
                <Switch
                  aria-label={t("subscriptionForm.permanent")}
                  checked={field.value}
                  onCheckedChange={(on) => {
                    field.onChange(on);
                    if (on) {
                      setValue("auto_renew", false);
                      setValue("trial_end", "");
                      setValue("next_billing_date", "");
                    }
                  }}
                />
              )}
            />
          </div>
        </div>
      </div>

      {/* Amount, currency and cycle on one line: "按 1 月". */}
      <div className={`grid gap-4 ${permanent ? "grid-cols-2" : "grid-cols-3"}`}>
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
        {!permanent ? (
          <div className="flex flex-col gap-2">
            {/* Interval and unit read as one "every N <unit>" control. */}
            <Label htmlFor="billing_interval">{t("subscriptionForm.billingCycle")}</Label>
            <div className="flex items-center gap-2">
              <span className="text-muted-foreground shrink-0 text-sm">
                {t("subscriptionForm.every")}
              </span>
              <Input
                id="billing_interval"
                type="number"
                min={1}
                className="w-16"
                aria-invalid={!!errors.billing_interval}
                aria-label={t("subscriptionForm.billingInterval")}
                {...register("billing_interval")}
              />
              <Controller
                control={control}
                name="billing_unit"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger
                      className="flex-1"
                      aria-invalid={!!errors.billing_unit}
                      aria-label={t("subscriptionForm.billingUnit")}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {units.map((u) => (
                        <SelectItem key={u} value={u}>
                          {t(`unit.${u}`, { count: Number(watch("billing_interval")) || 1 })}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
            </div>
            {err(errors.billing_interval?.message)}
          </div>
        ) : null}
      </div>

      {/* One row: start date, next renewal (edit only), auto-renew last. */}
      <div
        className={`grid gap-4 ${
          permanent ? "grid-cols-1" : initial ? "grid-cols-3" : "grid-cols-2"
        }`}
      >
        <div className="flex flex-col gap-2">
          <Label htmlFor="sub-start-date">{t("subscriptionForm.startDate")}</Label>
          <Controller
            control={control}
            name="start_date"
            render={({ field }) => (
              <DatePicker
                id="sub-start-date"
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
        {initial && !permanent ? (
          <div className="flex flex-col gap-2">
            <Label htmlFor="sub-next-billing">{t("subscriptionForm.nextRenewal")}</Label>
            <Controller
              control={control}
              name="next_billing_date"
              render={({ field }) => (
                <DatePicker
                  id="sub-next-billing"
                  value={field.value}
                  onChange={(next) => field.onChange(next ?? "")}
                  placeholder={t("subscriptionForm.nextRenewal")}
                  clearable={false}
                />
              )}
            />
            {err(errors.next_billing_date?.message)}
          </div>
        ) : null}
        {!permanent ? (
          <div className="flex flex-col gap-2">
            <Label>{t("subscriptionForm.autoRenew")}</Label>
            {/* Switch only: the label above already says what it does. */}
            <div className="flex h-9 items-center gap-3">
              <Controller
                control={control}
                name="auto_renew"
                render={({ field }) => (
                  <Switch checked={field.value} onCheckedChange={field.onChange} />
                )}
              />
            </div>
          </div>
        ) : null}
      </div>

      {!permanent ? (
        <>
          {/* Trials are opt-in: the date only appears once the switch is on. */}
          <div className="flex flex-col gap-2">
            <Label>{t("subscriptionForm.hasTrial")}</Label>
            <Controller
              control={control}
              name="trial_end"
              render={({ field }) => {
                const hasTrial = !!field.value;
                return (
                  <div className="flex h-9 items-center gap-3">
                    <Switch
                      checked={hasTrial}
                      onCheckedChange={(on) =>
                        field.onChange(on ? format(addDays(new Date(), 7), "yyyy-MM-dd") : "")
                      }
                    />
                    {hasTrial ? (
                      <DatePicker
                        className="w-44"
                        value={field.value}
                        onChange={(next) => field.onChange(next ?? "")}
                        placeholder={t("subscriptionForm.trialEnd")}
                      />
                    ) : (
                      <span className="text-muted-foreground text-xs">
                        {t("subscriptionForm.hasTrialHint")}
                      </span>
                    )}
                  </div>
                );
              }}
            />
            {err(errors.trial_end?.message)}
          </div>
        </>
      ) : null}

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

      <div className="flex flex-col gap-2">
        <Label htmlFor="notes">{t("subscriptionForm.notes")}</Label>
        <Textarea
          id="notes"
          placeholder={t("subscriptionForm.notesPlaceholder")}
          rows={3}
          {...register("notes")}
        />
      </div>

      <Controller
        control={control}
        name="tags"
        render={({ field }) => (
          <TagPicker
            id="sub-tags"
            label={t("tags.label")}
            value={field.value ?? []}
            onChange={field.onChange}
          />
        )}
      />

      {/* Create only: book the first payment alongside the subscription. */}
      {!initial ? (
        <div className="flex items-start justify-between gap-3 rounded-md border p-3">
          <div className="flex flex-col gap-0.5">
            <span className="text-sm font-medium">{t("subscriptionForm.recordPayment")}</span>
            <span className="text-muted-foreground text-xs">
              {t("subscriptionForm.recordPaymentHint", {
                date: watch("start_date") || "—",
              })}
            </span>
          </div>
          <Controller
            control={control}
            name="record_payment"
            render={({ field }) => (
              <Switch
                aria-label={t("subscriptionForm.recordPayment")}
                checked={!!field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
        </div>
      ) : null}

      <div className="flex justify-end gap-2 border-t pt-4">
        {onCancel && (
          <Button type="button" variant="outline" onClick={onCancel}>
            {cancelLabel}
          </Button>
        )}
        <Button type="submit" disabled={submitting}>
          {submitLabel}
        </Button>
      </div>
    </form>
  );
}
