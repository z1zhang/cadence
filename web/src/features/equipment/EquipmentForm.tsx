import { useEffect, useMemo, useState } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";

import type { Equipment } from "@/lib/api-client";
import { useCategories, categoryTree } from "@/hooks/use-categories";
import { useEquipmentBundles } from "@/hooks/use-equipment-bundles";
import { useWorkspace } from "@/lib/currency";
import { CurrencySelect } from "@/components/data-display/CurrencySelect";
import { LogoPicker } from "@/components/data-display/LogoPicker";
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
import { Textarea } from "@/components/ui/textarea";
import { format } from "date-fns";

// Radix forbids an empty item value; "no category" travels as this key.
const NO_CATEGORY = "__none__";
const NO_BUNDLE = "__no_bundle__";
const NEW_BUNDLE = "__new_bundle__";
const NO_VENDOR = "__no_vendor__";
const CUSTOM_VENDOR = "__custom_vendor__";
const VENDOR_PRESETS = [
  { value: "京东", labelKey: "equipment.vendorPreset.jd" },
  { value: "淘宝", labelKey: "equipment.vendorPreset.taobao" },
  { value: "拼多多", labelKey: "equipment.vendorPreset.pdd" },
  { value: "抖音", labelKey: "equipment.vendorPreset.douyin" },
  { value: "闲鱼", labelKey: "equipment.vendorPreset.xianyu" },
  { value: "官网", labelKey: "equipment.vendorPreset.official" },
] as const;
const VENDOR_VALUES: readonly string[] = VENDOR_PRESETS.map((preset) => preset.value);

function buildSchema(t: (k: string, o?: Record<string, unknown>) => string) {
  return z.object({
    name: z.string().min(1, t("errors.required")),
    category_id: z.string().optional(),
    bundle_name: z
      .string()
      .max(120, t("errors.maxLength", { max: 120 }))
      .optional(),
    image_url: z.string().optional(),
    brand: z.string().optional(),
    model: z.string().optional(),
    serial_number: z.string().optional(),
    purchase_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, t("errors.dateFormat")),
    purchase_price: z.string().regex(/^\d+(\.\d+)?$/, t("errors.amountFormat")),
    currency: z.string().length(3, t("errors.currencyInvalid")),
    expected_lifespan_months: z
      .string()
      .optional()
      .refine((v) => !v || /^\d+$/.test(v), t("errors.intervalInvalid")),
    warranty_end: z.string().optional(),
    vendor: z.string().optional(),
    notes: z.string().optional(),
  });
}

export type EquipmentFormValues = z.infer<ReturnType<typeof buildSchema>>;

/** Create/edit form for one piece of equipment. */
export function EquipmentForm({
  initial,
  submitting,
  submitLabel,
  cancelLabel,
  onSubmit,
  onCancel,
}: {
  initial?: Equipment;
  submitting?: boolean;
  submitLabel: string;
  cancelLabel: string;
  onSubmit: (values: EquipmentFormValues) => void;
  onCancel?: () => void;
}) {
  const { t } = useTranslation();
  const { data: ws } = useWorkspace();
  const { data: categories = [] } = useCategories("equipment");
  const { data: bundles = [] } = useEquipmentBundles();
  const categoryOptions = useMemo(() => {
    const out: { id: string; name: string; depth: number }[] = [];
    for (const parent of categoryTree(categories)) {
      out.push({ id: parent.id, name: parent.name, depth: 0 });
      for (const child of parent.children) out.push({ id: child.id, name: child.name, depth: 1 });
    }
    return out;
  }, [categories]);
  const schema = useMemo(() => buildSchema(t), [t]);

  const {
    register,
    handleSubmit,
    control,
    setValue,
    getValues,
    setError,
    clearErrors,
    watch,
    formState: { errors },
  } = useForm<EquipmentFormValues>({
    resolver: zodResolver(schema),
    defaultValues: initial
      ? {
          name: initial.name,
          category_id: initial.category_id ?? "",
          bundle_name: initial.bundle_name || undefined,
          image_url: initial.image_url ?? undefined,
          brand: initial.brand || undefined,
          model: initial.model || undefined,
          serial_number: initial.serial_number || undefined,
          purchase_date: initial.purchase_date.slice(0, 10),
          purchase_price: initial.purchase_price,
          currency: initial.currency,
          expected_lifespan_months: initial.expected_lifespan_months
            ? String(initial.expected_lifespan_months)
            : undefined,
          warranty_end: initial.warranty_end?.slice(0, 10),
          vendor: initial.vendor || undefined,
          notes: initial.notes || undefined,
        }
      : {
          category_id: "",
          purchase_date: format(new Date(), "yyyy-MM-dd"),
          currency: ws?.workspace.base_currency ?? "",
        },
  });

  // The base currency may resolve after the dialog first mounts. Keep the
  // new-item default in sync so the form is immediately submittable.
  useEffect(() => {
    if (!initial && !getValues("currency") && ws?.workspace.base_currency) {
      setValue("currency", ws.workspace.base_currency);
    }
  }, [getValues, initial, setValue, ws?.workspace.base_currency]);

  const [creatingBundle, setCreatingBundle] = useState(false);
  const [customVendor, setCustomVendor] = useState(() => {
    const vendor = initial?.vendor.trim() ?? "";
    return !!vendor && !VENDOR_VALUES.includes(vendor);
  });
  const err = (msg?: string) => (msg ? <p className="text-destructive text-sm">{msg}</p> : null);

  const imageUrl = watch("image_url");

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) =>
        void handleSubmit((values) => {
          if (creatingBundle && !values.bundle_name?.trim()) {
            setError("bundle_name", { type: "required", message: t("errors.required") });
            return;
          }
          onSubmit(values);
        })(e)
      }
    >
      {/* Icon owns a full row: preview, icon search and a local upload. */}
      <LogoPicker
        value={imageUrl || undefined}
        onChange={(selection) =>
          setValue("image_url", selection?.logo_url ?? "", { shouldDirty: true })
        }
      />

      <div className="grid grid-cols-[1fr_10rem] gap-4">
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-name">{t("equipment.name")}</Label>
          <Input
            id="eq-name"
            placeholder={t("equipment.namePlaceholder")}
            aria-invalid={!!errors.name}
            {...register("name")}
          />
          {err(errors.name?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label>{t("equipment.category")}</Label>
          <Controller
            control={control}
            name="category_id"
            render={({ field }) => (
              <Select
                value={field.value || NO_CATEGORY}
                onValueChange={(v) => field.onChange(v === NO_CATEGORY ? "" : v)}
              >
                <SelectTrigger aria-label={t("equipment.category")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_CATEGORY}>{t("equipment.noCategory")}</SelectItem>
                  {categoryOptions.map((c) => (
                    <SelectItem
                      key={c.id}
                      value={c.id}
                      className={c.depth === 1 ? "pl-8" : undefined}
                    >
                      {c.name}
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
          <Label htmlFor="eq-brand">{t("equipment.brand")}</Label>
          <Input id="eq-brand" {...register("brand")} />
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-model">{t("equipment.model")}</Label>
          <Input id="eq-model" {...register("model")} />
        </div>
      </div>

      <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-purchase-date">{t("equipment.purchaseDate")}</Label>
          <Controller
            control={control}
            name="purchase_date"
            render={({ field }) => (
              <DatePicker
                id="eq-purchase-date"
                value={field.value}
                onChange={(next) => field.onChange(next ?? "")}
                placeholder={t("equipment.purchaseDate")}
                clearable={false}
                aria-invalid={!!errors.purchase_date}
              />
            )}
          />
          {err(errors.purchase_date?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-price">{t("equipment.price")}</Label>
          <Input
            id="eq-price"
            inputMode="decimal"
            aria-invalid={!!errors.purchase_price}
            {...register("purchase_price")}
          />
          {err(errors.purchase_price?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label>{t("equipment.currency")}</Label>
          <Controller
            control={control}
            name="currency"
            render={({ field }) => (
              <CurrencySelect value={field.value} onValueChange={field.onChange} />
            )}
          />
          {err(errors.currency?.message)}
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-life">{t("equipment.lifespan")}</Label>
          <div className="relative">
            <Input
              id="eq-life"
              type="number"
              min={0}
              step={1}
              inputMode="numeric"
              className="pr-12"
              aria-invalid={!!errors.expected_lifespan_months}
              {...register("expected_lifespan_months")}
            />
            {/* Unit sits after the field instead of inside the label. */}
            <span className="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm">
              {t("equipment.monthsUnit")}
            </span>
          </div>
        </div>
      </div>
      <div className="flex flex-wrap items-start gap-4">
        <div className="flex w-36 shrink-0 flex-col gap-2">
          <Label htmlFor="eq-warranty-end">{t("equipment.warrantyEnd")}</Label>
          <Controller
            control={control}
            name="warranty_end"
            render={({ field }) => (
              <DatePicker
                id="eq-warranty-end"
                value={field.value}
                onChange={(next) => field.onChange(next ?? "")}
                placeholder={t("equipment.warrantyEnd")}
                clearable
              />
            )}
          />
        </div>
        <div className="flex min-w-40 flex-1 flex-col gap-2">
          <Label htmlFor="eq-serial">{t("equipment.serial")}</Label>
          <Input id="eq-serial" {...register("serial_number")} />
        </div>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <div className="order-2 flex flex-col gap-2">
          <Label htmlFor="eq-vendor">{t("equipment.vendor")}</Label>
          <Controller
            control={control}
            name="vendor"
            render={({ field }) => {
              const current = field.value ?? "";
              const options: { value: string; labelKey: string }[] = [...VENDOR_PRESETS];
              if (!customVendor && current && !VENDOR_VALUES.includes(current)) {
                options.push({ value: current, labelKey: "" });
              }
              return (
                <div className="flex min-w-0 flex-wrap items-center gap-2">
                  <Select
                    value={customVendor ? CUSTOM_VENDOR : current || NO_VENDOR}
                    onValueChange={(value) => {
                      if (value === CUSTOM_VENDOR) {
                        setCustomVendor(true);
                        field.onChange("");
                        return;
                      }
                      setCustomVendor(false);
                      field.onChange(value === NO_VENDOR ? "" : value);
                    }}
                  >
                    <SelectTrigger
                      id="eq-vendor"
                      aria-label={t("equipment.vendor")}
                      className="w-32 shrink-0"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NO_VENDOR}>{t("equipment.noVendor")}</SelectItem>
                      {options.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.labelKey ? t(option.labelKey) : option.value}
                        </SelectItem>
                      ))}
                      <SelectItem value={CUSTOM_VENDOR}>{t("equipment.vendorCustom")}</SelectItem>
                    </SelectContent>
                  </Select>
                  {customVendor ? (
                    <Input
                      id="eq-vendor-custom"
                      autoFocus
                      maxLength={160}
                      placeholder={t("equipment.vendorCustomPlaceholder")}
                      aria-label={t("equipment.vendorCustomPlaceholder")}
                      value={current}
                      onChange={(event) => field.onChange(event.target.value)}
                      className="w-auto min-w-0 flex-1 basis-24"
                    />
                  ) : null}
                </div>
              );
            }}
          />
        </div>
        <div className="order-1 flex flex-col gap-2">
          <Label>{t("equipment.bundle")}</Label>
          <Controller
          control={control}
          name="bundle_name"
          render={({ field }) => {
            const current = field.value ?? "";
            const names = bundles.map((bundle) => bundle.name);
            if (!creatingBundle && current && !names.includes(current)) {
              names.push(current);
            }
            return (
              <>
                <Select
                  value={creatingBundle ? NEW_BUNDLE : current || NO_BUNDLE}
                  onValueChange={(value) => {
                    clearErrors("bundle_name");
                    if (value === NEW_BUNDLE) {
                      setCreatingBundle(true);
                      field.onChange("");
                      return;
                    }
                    setCreatingBundle(false);
                    field.onChange(value === NO_BUNDLE ? "" : value);
                  }}
                >
                  <SelectTrigger aria-label={t("equipment.bundle")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NO_BUNDLE}>{t("equipment.noBundle")}</SelectItem>
                    {names.map((name) => (
                      <SelectItem key={name} value={name}>
                        {name}
                      </SelectItem>
                    ))}
                    <SelectItem value={NEW_BUNDLE}>{t("equipment.bundleNew")}</SelectItem>
                  </SelectContent>
                </Select>
                {creatingBundle ? (
                  <>
                    <Input
                      id="eq-bundle-name"
                      autoFocus
                      maxLength={120}
                      placeholder={t("equipment.bundlePlaceholder")}
                      aria-label={t("equipment.bundlePlaceholder")}
                      value={current}
                      onChange={(event) => {
                        clearErrors("bundle_name");
                        field.onChange(event.target.value);
                      }}
                    />
                    {err(errors.bundle_name?.message)}
                  </>
                ) : null}
              </>
            );
          }}
        />
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <Label htmlFor="eq-notes">{t("equipment.notes")}</Label>
        <Textarea id="eq-notes" rows={2} {...register("notes")} />
      </div>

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
