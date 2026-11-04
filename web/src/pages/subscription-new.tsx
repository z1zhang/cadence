import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useNavigate } from "@tanstack/react-router";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { api, errorText } from "@/api/client";
import { PageHeader, PageHeaderContent } from "@/components/page-header";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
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

const decimalRe = /^\d+(\.\d+)?$/;

const formSchema = z.object({
  name: z.string().min(1),
  amount: z.string().regex(decimalRe),
  currency: z
    .string()
    .length(3)
    .regex(/^[A-Za-z]{3}$/)
    .transform((s) => s.toUpperCase()),
  billing_interval: z.coerce.number().int().min(1),
  billing_unit: z.enum(["day", "week", "month", "year"]),
  start_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/),
  trial_end: z.string().optional(),
  auto_renew: z.boolean(),
  notes: z.string().optional(),
});

type Form = z.input<typeof formSchema>;

const units = ["day", "week", "month", "year"] as const;

export function SubscriptionNewPage() {
  const { t } = useTranslation();
  const navigate = useNavigate({ from: "/subscriptions/new" });
  const queryClient = useQueryClient();

  const {
    register,
    handleSubmit,
    control,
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
      toast.success(t("toast.subscriptionCreated"));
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

  const err = (msg?: string) => (msg ? <p className="text-destructive text-sm">{msg}</p> : null);

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6">
      <PageHeader>
        <PageHeaderContent
          title={t("subscriptionForm.title")}
          description={t("subscriptionForm.subtitle")}
        />
      </PageHeader>

      <Card>
        <CardContent>
          <form
            className="flex flex-col gap-5"
            onSubmit={(e) => void handleSubmit(onSubmit)(e)}
          >
            {errors.root && err(errors.root.message as string)}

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
                  placeholder="289.00"
                  aria-invalid={!!errors.amount}
                  {...register("amount")}
                />
                {err(errors.amount?.message)}
              </div>
              <div className="flex flex-col gap-2">
                <Label htmlFor="currency">{t("subscriptionForm.currency")}</Label>
                <Input
                  id="currency"
                  placeholder="USD"
                  maxLength={3}
                  className="uppercase"
                  aria-invalid={!!errors.currency}
                  {...register("currency")}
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
                <Label htmlFor="start_date">{t("subscriptionForm.startDate")}</Label>
                <Input id="start_date" type="date" {...register("start_date")} />
                {err(errors.start_date?.message)}
              </div>
              <div className="flex flex-col gap-2">
                <Label htmlFor="trial_end">{t("subscriptionForm.trialEnd")}</Label>
                <Input id="trial_end" type="date" {...register("trial_end")} />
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
              <Input id="notes" {...register("notes")} />
            </div>

            <div className="mt-1 flex gap-2">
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
        </CardContent>
      </Card>
    </div>
  );
}
