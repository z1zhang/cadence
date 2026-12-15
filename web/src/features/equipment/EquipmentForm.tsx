import { useEffect, useMemo } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";

import type { Equipment } from "@/lib/api-client";
import { dictionaryTree, useDictionary } from "@/hooks/use-dictionary";
import { useWorkspace } from "@/lib/currency";
import { CurrencySelect } from "@/components/data-display/CurrencySelect";
import { LogoPicker } from "@/components/data-display/LogoPicker";
import { TagPicker } from "@/components/data-display/TagPicker";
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
const NO_BRAND = "__no_brand__";
const NO_VENDOR = "__no_vendor__";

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
    tags: z.array(z.string()).optional(),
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
  const { data: dictionary = [] } = useDictionary();
  const categories = useMemo(
    () => dictionary.filter((item) => item.kind === "equipment_category"),
    [dictionary],
  );
  const brands = useMemo(
    () => dictionary.filter((item) => item.kind === "brand"),
    [dictionary],
  );
  const vendors = useMemo(
    () => dictionary.filter((item) => item.kind === "purchase_channel"),
    [dictionary],
  );
  const bundles = useMemo(
    () => dictionary.filter((item) => item.kind === "equipment_bundle"),
    [dictionary],
  );
  const categoryOptions = useMemo(() => {
    const out: { id: string; name: string; depth: number }[] = [];
    for (const parent of dictionaryTree(categories)) {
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
          tags: initial.tags ?? [],
        }
      : {
          category_id: "",
          purchase_date: format(new Date(), "yyyy-MM-dd"),
          currency: ws?.workspace.base_currency ?? "",
          tags: [],
        },
  });

  // The base currency may resolve after the dialog first mounts. Keep the
  // new-item default in sync so the form is immediately submittable.
  useEffect(() => {
    if (!initial && !getValues("currency") && ws?.workspace.base_currency) {
      setValue("currency", ws.workspace.base_currency);
    }
  }, [getValues, initial, setValue, ws?.workspace.base_currency]);

  const err = (msg?: string) => (msg ? <p className="text-destructive text-sm">{msg}</p> : null);

  const imageUrl = watch("image_url");

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => void handleSubmit(onSubmit)(e)}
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

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-[10rem_minmax(0,1fr)]">
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-brand">{t("equipment.brand")}</Label>
          <Controller
            control={control}
            name="brand"
            render={({ field }) => (
              <Select
                value={field.value || NO_BRAND}
                onValueChange={(value) => field.onChange(value === NO_BRAND ? "" : value)}
              >
                <SelectTrigger
                  id="eq-brand"
                  aria-label={t("equipment.brand")}
                  className="w-full"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_BRAND}>{t("equipment.noBrand")}</SelectItem>
                  {brands.map((item) => (
                    <SelectItem key={item.id} value={item.name}>
                      {item.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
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
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-vendor">{t("equipment.vendor")}</Label>
          <Controller
            control={control}
            name="vendor"
            render={({ field }) => (
              <Select
                value={field.value || NO_VENDOR}
                onValueChange={(value) => field.onChange(value === NO_VENDOR ? "" : value)}
              >
                <SelectTrigger
                  id="eq-vendor"
                  aria-label={t("equipment.vendor")}
                  className="w-full"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_VENDOR}>{t("equipment.noVendor")}</SelectItem>
                  {vendors.map((item) => (
                    <SelectItem key={item.id} value={item.name}>
                      {item.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor="eq-bundle">{t("equipment.bundle")}</Label>
          <Controller
            control={control}
            name="bundle_name"
            render={({ field }) => (
              <Select
                value={field.value || NO_BUNDLE}
                onValueChange={(value) => field.onChange(value === NO_BUNDLE ? "" : value)}
              >
                <SelectTrigger
                  id="eq-bundle"
                  aria-label={t("equipment.bundle")}
                  className="w-full"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_BUNDLE}>{t("equipment.noBundle")}</SelectItem>
                  {bundles.map((bundle) => (
                    <SelectItem key={bundle.id} value={bundle.name}>
                      {bundle.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
      </div>

      <Controller
        control={control}
        name="tags"
        render={({ field }) => (
          <TagPicker
            id="eq-tags"
            label={t("tags.label")}
            value={field.value ?? []}
            onChange={field.onChange}
          />
        )}
      />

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
