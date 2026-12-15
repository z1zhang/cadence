import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PlusIcon, Trash2Icon } from "lucide-react";

import { api, errorText, type CurrencyRow, type ExchangeRate } from "@/lib/api-client";
import { useCurrencies, useCurrencyName, useExchangeRates, useWorkspace } from "@/lib/currency";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { ErrorState } from "@/components/feedback/ErrorState";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

export function CurrencySection() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const ws = useWorkspace();
  const curs = useCurrencies();
  const ratesQuery = useExchangeRates();
  const nameOf = useCurrencyName();
  // Removing a currency is destructive (it disappears from forms and
  // conversion), so it goes through a confirmation like other deletes.
  const [removeTarget, setRemoveTarget] = useState<string | null>(null);

  const invalidate = (keys: string[][]) => {
    for (const key of keys) void queryClient.invalidateQueries({ queryKey: key });
  };

  const patchWorkspace = useMutation({
    mutationFn: async (body: {
      name: string;
      base_currency: string;
      timezone: string;
      display_converted?: boolean;
    }) => {
      const { data, error } = await api.PATCH("/workspaces/current", { body });
      if (error) throw error;
      return data;
    },
    onSuccess: (_data, vars) => {
      invalidate([["workspace"], ["analytics"], ["exchange-rates"]]);
      // Switching the base currency (no display_converted in the patch):
      // recorded rates no longer apply and must be re-entered.
      if (vars.display_converted === undefined) toast.info(t("currencySettings.baseHint"));
      else toast.success(t("currencySettings.toastWorkspaceSaved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const addCurrency = useMutation({
    mutationFn: async (code: string) => {
      const { error } = await api.POST("/currencies", { body: { code } });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate([["currencies"]]);
      toast.success(t("currencySettings.toastSaved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const removeCurrency = useMutation({
    mutationFn: async (code: string) => {
      const { error } = await api.DELETE("/currencies/{code}", {
        params: { path: { code } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate([["currencies"], ["exchange-rates"]]);
      toast.success(t("currencySettings.toastRemoved"));
      setRemoveTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  // Hooks must run on every render: keep the memos above the error
  // branch, otherwise a query turning into an error renders fewer hooks
  // than the previous render and React throws.
  const currencies = curs.data?.currencies ?? [];
  const available = curs.data?.available ?? [];
  const latestRates = useMemo(
    () => new Map((ratesQuery.data?.rates ?? []).map((r) => [r.quote_currency, r])),
    [ratesQuery.data],
  );

  if (ws.isError || curs.isError || ratesQuery.isError) {
    return (
      <ErrorState
        message={errorText(ws.error ?? curs.error ?? ratesQuery.error)}
        onRetry={() => {
          if (ws.isError) void ws.refetch();
          if (curs.isError) void curs.refetch();
          if (ratesQuery.isError) void ratesQuery.refetch();
        }}
      />
    );
  }

  const workspace = ws.data?.workspace;

  return (
    <div className="flex flex-col gap-6">
      {/* Base currency + global conversion toggle */}
      <Card>
        <CardHeader>
          <CardTitle>{t("currencySettings.baseCurrency")}</CardTitle>
          <CardDescription>{t("currencySettings.baseCurrencyDesc")}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-wrap items-start gap-6">
          <div className="flex w-60 flex-col gap-2">
            <Label>{t("currencySettings.baseCurrency")}</Label>
            <Select
              value={workspace?.base_currency ?? ""}
              disabled={!workspace || patchWorkspace.isPending}
              onValueChange={(base) => {
                if (!workspace) return;
                patchWorkspace.mutate({
                  name: workspace.name,
                  base_currency: base,
                  timezone: workspace.timezone,
                });
              }}
            >
              <SelectTrigger aria-label={t("currencySettings.baseCurrency")}>
                <SelectValue placeholder={t("common.loading")} />
              </SelectTrigger>
              <SelectContent>
                {available.map((a) => (
                  <SelectItem key={a.code} value={a.code}>
                    {a.code}
                    {nameOf(a.code) !== a.code ? (
                      <span className="text-muted-foreground ml-2 text-xs">{nameOf(a.code)}</span>
                    ) : null}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">{t("currencySettings.baseHint")}</p>
          </div>

          {/* div, not label: a label wrapping the (button-based) switch
              toggles it twice per click. */}
          <div className="flex w-60 flex-col gap-2">
            <Label>{t("currencySettings.displayConverted")}</Label>
            <div className="flex h-9 items-center">
              <Switch
                aria-label={t("currencySettings.displayConverted")}
                checked={workspace?.display_converted ?? false}
                disabled={!workspace || patchWorkspace.isPending}
                onCheckedChange={(checked) => {
                  if (!workspace) return;
                  patchWorkspace.mutate({
                    name: workspace.name,
                    base_currency: workspace.base_currency,
                    timezone: workspace.timezone,
                    display_converted: checked,
                  });
                }}
              />
            </div>
            <p className="text-muted-foreground text-xs">
              {t("currencySettings.displayConvertedDesc")}
            </p>
          </div>
        </CardContent>
      </Card>

      {/* Configured currencies + append-only rate history */}
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="flex flex-col gap-1.5">
              <CardTitle>{t("currencySettings.currencies")}</CardTitle>
              <CardDescription>{t("currencySettings.currenciesDesc")}</CardDescription>
            </div>
            <AddCurrencyRow
              options={available
                .map((a) => a.code)
                .filter((c) => !currencies.some((row) => row.code === c) && c !== workspace?.base_currency)
                .sort()}
              disabled={addCurrency.isPending}
              onAdd={(code) => addCurrency.mutate(code)}
            />
          </div>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <CurrencyTable
            rows={currencies}
            latestRates={latestRates}
            base={workspace?.base_currency}
            saving={addCurrency.isPending || removeCurrency.isPending}
            onRemove={(code) => setRemoveTarget(code)}
          />
          <p className="text-muted-foreground text-xs">{t("currencySettings.rateHint")}</p>
        </CardContent>
      </Card>

      <ConfirmDialog
        open={!!removeTarget}
        onOpenChange={(open) => !open && setRemoveTarget(null)}
        title={t("common.confirmRemove", { name: removeTarget ?? "" })}
        description={t("currencySettings.removeHint")}
        confirmLabel={t("currencySettings.remove")}
        destructive
        onConfirm={() => removeTarget && removeCurrency.mutate(removeTarget)}
      />
    </div>
  );
}

function CurrencyTable({
  rows,
  latestRates,
  base,
  saving,
  onRemove,
}: {
  rows: CurrencyRow[];
  latestRates: Map<string, ExchangeRate>;
  base?: string;
  saving: boolean;
  onRemove: (code: string) => void;
}) {
  const { t } = useTranslation();
  const nameOf = useCurrencyName();

  const baseRow = base
    ? [{ code: base, updated_at: "", isBase: true }]
    : [];

  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t("currencySettings.code")}</TableHead>
            <TableHead>{t("currencySettings.currentRate")}</TableHead>
            <TableHead className="text-right">{t("currencySettings.actions")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {baseRow.map((row) => (
            <TableRow key={row.code}>
              <TableCell>
                {row.code}
                {nameOf(row.code) !== row.code ? (
                  <span className="text-muted-foreground ml-2 text-xs">{nameOf(row.code)}</span>
                ) : null}
              </TableCell>
              <TableCell className="text-muted-foreground">
                {t("currencySettings.isBase")}
              </TableCell>
              <TableCell />
            </TableRow>
          ))}
          {rows.map((row) => {
            const latest = latestRates.get(row.code);
            const name = nameOf(row.code);
            return (
              <TableRow key={row.code}>
                <TableCell>
                  {row.code}
                  {name !== row.code ? (
                    <span className="text-muted-foreground ml-2 text-xs">{name}</span>
                  ) : null}
                </TableCell>
                <TableCell className="text-muted-foreground tabular-nums">
                  {latest ? (
                    <>
                      {/* Read as "1 EUR = 7.15 CNY", not a bare number. */}
                      {base
                        ? t("currencySettings.rateLine", {
                            quote: row.code,
                            rate: latest.rate,
                            base,
                          })
                        : latest.rate}
                      <span className="block text-xs">
                        {latest.rate_date} ·{" "}
                        {latest.source === "manual"
                          ? t("currencySettings.sourceManual")
                          : latest.source}
                      </span>
                    </>
                  ) : (
                    "—"
                  )}
                </TableCell>
                <TableCell className="text-right">
                  <div className="flex justify-end gap-1">
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <Button
                          variant="destructive-ghost"
                          size="icon-sm"
                          disabled={saving}
                          aria-label={t("currencySettings.remove")}
                          onClick={() => onRemove(row.code)}
                        >
                          <Trash2Icon />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>{t("currencySettings.remove")}</TooltipContent>
                    </Tooltip>
                  </div>
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}

function AddCurrencyRow({
  options,
  disabled,
  onAdd,
}: {
  options: string[];
  disabled: boolean;
  onAdd: (code: string) => void;
}) {
  const { t } = useTranslation();
  const nameOf = useCurrencyName();
  const [code, setCode] = useState<string>("");

  return (
    <div className="flex flex-wrap items-end gap-2">
      <div className="flex w-56 flex-col gap-1.5">
        <Label>{t("currencySettings.code")}</Label>
        {/* Keep the value controlled at all times: switching from undefined
            to a string makes Radix warn and drops the placeholder. */}
        <Select value={code} onValueChange={setCode} disabled={disabled}>
          <SelectTrigger aria-label={t("currencySettings.code")}>
            <SelectValue placeholder={t("currencySettings.code")} />
          </SelectTrigger>
          <SelectContent>
            {options.map((c) => (
              <SelectItem key={c} value={c}>
                {c}
                {nameOf(c) !== c ? (
                  <span className="text-muted-foreground ml-2 text-xs">{nameOf(c)}</span>
                ) : null}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <Button variant="outline" disabled={disabled || !code} onClick={() => {
        onAdd(code);
        setCode("");
      }}>
        <PlusIcon className="size-4" />
        {t("currencySettings.add")}
      </Button>
    </div>
  );
}
