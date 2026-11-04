import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useNavigate } from "@tanstack/react-router";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";

import { api, errorText } from "@/api/client";
import { Button, Card, FieldError, Input, Label } from "@/components/ui";

// Amount stays a string end-to-end (plan §8.8 — no JS Number).
const decimalRe = /^\d+(\.\d+)?$/;

const formSchema = z.object({
  name: z.string().min(1, "Name is required").max(200),
  amount: z.string().regex(decimalRe, "Enter a positive decimal amount, e.g. 9.99"),
  currency: z
    .string()
    .length(3, "ISO 4217 code, 3 letters")
    .regex(/^[A-Za-z]{3}$/, "ISO 4217 code, 3 letters")
    .transform((s) => s.toUpperCase()),
  billing_interval: z.coerce.number().int().min(1, "Must be ≥ 1"),
  billing_unit: z.enum(["day", "week", "month", "year"]),
  start_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Use YYYY-MM-DD"),
  trial_end: z.string().optional(),
  auto_renew: z.boolean(),
  notes: z.string().max(5000).optional(),
});

type Form = z.input<typeof formSchema>;

export function SubscriptionNewPage() {
  const { t } = useTranslation();
  const navigate = useNavigate({ from: "/subscriptions/new" });
  const queryClient = useQueryClient();

  const {
    register,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm<Form>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      billing_interval: 1,
      billing_unit: "month",
      auto_renew: true,
    },
  });

  const create = useMutation({
    mutationFn: async (body: Record<string, unknown>) => {
      const { data, error } = await api.POST("/subscriptions", { body });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void navigate({ to: "/subscriptions" });
    },
    onError: (err) => {
      setError("root", { message: errorText(err) });
    },
  });

  const onSubmit = (values: Form) => {
    const body: Record<string, unknown> = { ...values };
    if (!values.trial_end) delete body.trial_end;
    create.mutate(body);
  };

  return (
    <div className="mx-auto max-w-xl">
      <h1 className="mb-4 text-xl font-semibold">{t("subscriptionForm.title")}</h1>
      <Card className="p-6">
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit(onSubmit)(e)}
        >
          <FieldError>{errors.root?.message}</FieldError>

          <div>
            <Label htmlFor="name">{t("subscriptionForm.name")}</Label>
            <Input id="name" placeholder={t("subscriptionForm.namePlaceholder")} {...register("name")} />
            <FieldError>{errors.name?.message}</FieldError>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div>
              <Label htmlFor="amount">{t("subscriptionForm.amount")}</Label>
              <Input id="amount" inputMode="decimal" placeholder="289.00" {...register("amount")} />
              <FieldError>{errors.amount?.message}</FieldError>
            </div>
            <div>
              <Label htmlFor="currency">{t("subscriptionForm.currency")}</Label>
              <Input id="currency" placeholder="USD" maxLength={3} {...register("currency")} />
              <FieldError>{errors.currency?.message}</FieldError>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div>
              <Label htmlFor="billing_interval">{t("subscriptionForm.billingInterval")}</Label>
              <Input
                id="billing_interval"
                type="number"
                min={1}
                {...register("billing_interval")}
              />
              <FieldError>{errors.billing_interval?.message}</FieldError>
            </div>
            <div>
              <Label htmlFor="billing_unit">{t("subscriptionForm.billingUnit")}</Label>
              <select
                id="billing_unit"
                className="h-9 w-full rounded-md border border-border bg-transparent px-3 text-sm"
                {...register("billing_unit")}
              >
                <option value="day">{t("cycle.day")}</option>
                <option value="week">{t("cycle.week")}</option>
                <option value="month">{t("cycle.month")}</option>
                <option value="year">{t("cycle.year")}</option>
              </select>
              <FieldError>{errors.billing_unit?.message}</FieldError>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div>
              <Label htmlFor="start_date">{t("subscriptionForm.startDate")}</Label>
              <Input id="start_date" type="date" {...register("start_date")} />
              <FieldError>{errors.start_date?.message}</FieldError>
            </div>
            <div>
              <Label htmlFor="trial_end">{t("subscriptionForm.trialEnd")}</Label>
              <Input id="trial_end" type="date" {...register("trial_end")} />
              <FieldError>{errors.trial_end?.message}</FieldError>
            </div>
          </div>

          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" className="h-4 w-4" {...register("auto_renew")} />
            {t("subscriptionForm.autoRenew")}
          </label>

          <div>
            <Label htmlFor="notes">{t("subscriptionForm.notes")}</Label>
            <Input id="notes" {...register("notes")} />
          </div>

          <div className="mt-2 flex gap-2">
            <Button type="submit" disabled={isSubmitting || create.isPending}>
              {create.isPending ? t("subscriptionForm.creating") : t("subscriptionForm.create")}
            </Button>
            <Button
              type="button"
              variant="outline"
              onClick={() => void navigate({ to: "/subscriptions" })}
            >
              {t("common.cancel")}
            </Button>
          </div>
        </form>
      </Card>
    </div>
  );
}
