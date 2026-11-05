import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PlusIcon, TrashIcon } from "lucide-react";

import { api, errorText } from "@/lib/api-client";
import { useCurrencies, useWorkspace } from "@/lib/currency";
import { ErrorState } from "@/components/feedback/ErrorState";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

export function CurrencySettingsPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const ws = useWorkspace();
  const curs = useCurrencies();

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
      invalidate([["workspace"], ["analytics"], ["currencies"]]);
      // Switching the base currency (no display_converted in the patch):
      // rates must be re-entered.
      if (vars.display_converted === undefined) toast.info(t("currencySettings.baseHint"));
      else toast.success(t("currencySettings.toastWorkspaceSaved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const upsertCurrency = useMutation({
    mutationFn: async (vars: { code: string; rate: string }) => {
      const { data, error } = await api.POST("/currencies", {
        body: { code: vars.code, rate_to_base: vars.rate },
      });
      if (error) throw error;
      return data;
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
      invalidate([["currencies"]]);
      toast.success(t("currencySettings.toastRemoved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  if (ws.isError || curs.isError) {
    return (
      <ErrorState
        message={errorText(ws.error ?? curs.error)}
        onRetry={() => {
          if (ws.isError) void ws.refetch();
          if (curs.isError) void curs.refetch();
        }}
      />
    );
  }

  const workspace = ws.data?.workspace;
  const currencies = curs.data?.currencies ?? [];
  const available = curs.data?.available ?? [];
  const names = useMemo(() => new Map(available.map((a) => [a.code, a.name])), [available]);

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6">
      <PageHeader
        title={t("currencySettings.title")}
        description={t("currencySettings.subtitle")}
      />

      {/* Base currency + global conversion toggle */}
      <Card>
        <CardHeader>
          <CardTitle>{t("currencySettings.baseCurrency")}</CardTitle>
          <CardDescription>{t("currencySettings.baseCurrencyDesc")}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-5">
          <div className="flex flex-col gap-2">
            <Label>{t("currencySettings.baseCurrency")}</Label>
            <Select
              value={workspace?.base_currency}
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
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {available.map((a) => (
                  <SelectItem key={a.code} value={a.code}>
                    {a.code} — {a.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">{t("currencySettings.baseHint")}</p>
          </div>

          <label className="flex cursor-pointer items-center justify-between rounded-md border p-3">
            <span className="flex flex-col">
              <span className="text-sm font-medium">{t("currencySettings.displayConverted")}</span>
              <span className="text-muted-foreground text-xs">
                {t("currencySettings.displayConvertedDesc")}
              </span>
            </span>
            <Switch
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
          </label>
        </CardContent>
      </Card>

      {/* Configured currencies + add form */}
      <Card>
        <CardHeader>
          <CardTitle>{t("currencySettings.currencies")}</CardTitle>
          <CardDescription>{t("currencySettings.currenciesDesc")}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <CurrencyTable
            rows={currencies}
            names={names}
            base={workspace?.base_currency}
            saving={upsertCurrency.isPending || removeCurrency.isPending}
            onSave={(code, rate) => upsertCurrency.mutate({ code, rate })}
            onRemove={(code) => removeCurrency.mutate(code)}
          />
          <AddCurrencyRow
            options={available
              .map((a) => a.code)
              .filter((c) => !currencies.some((row) => row.code === c) && c !== workspace?.base_currency)
              .sort()}
            names={names}
            base={workspace?.base_currency}
            disabled={upsertCurrency.isPending}
            onAdd={(code, rate) => upsertCurrency.mutate({ code, rate })}
          />
          <p className="text-muted-foreground text-xs">{t("currencySettings.rateHint")}</p>
        </CardContent>
      </Card>
    </div>
  );
}

function CurrencyTable({
  rows,
  names,
  base,
  saving,
  onSave,
  onRemove,
}: {
  rows: { code: string; rate_to_base: string; updated_at: string }[];
  names: Map<string, string>;
  base?: string;
  saving: boolean;
  onSave: (code: string, rate: string) => void;
  onRemove: (code: string) => void;
}) {
  const { t } = useTranslation();
  const [drafts, setDrafts] = useState<Record<string, string>>({});

  const baseRow = base
    ? [{ code: base, rate_to_base: "1", updated_at: "", isBase: true }]
    : [];

  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t("currencySettings.code")}</TableHead>
            <TableHead>{t("currencySettings.name")}</TableHead>
            <TableHead>{t("currencySettings.rateShort")}</TableHead>
            <TableHead className="text-right">{t("currencySettings.actions")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {baseRow.map((row) => (
            <TableRow key={row.code}>
              <TableCell className="font-medium">{row.code}</TableCell>
              <TableCell className="text-muted-foreground">
                {names.get(row.code) ?? "—"}
              </TableCell>
              <TableCell className="text-muted-foreground tabular-nums">
                1 = 1 {row.code}
              </TableCell>
              <TableCell className="text-muted-foreground text-right text-xs">
                {t("currencySettings.baseCurrency")}
              </TableCell>
            </TableRow>
          ))}
          {rows.map((row) => {
            const draft = drafts[row.code];
            const dirty = draft !== undefined && draft !== row.rate_to_base;
            return (
              <TableRow key={row.code}>
                <TableCell className="font-medium">{row.code}</TableCell>
                <TableCell className="text-muted-foreground">
                  {names.get(row.code) ?? "—"}
                </TableCell>
                <TableCell>
                  <Input
                    className="h-8 w-32 tabular-nums"
                    inputMode="decimal"
                    aria-label={t("currencySettings.rate")}
                    value={draft ?? row.rate_to_base}
                    onChange={(e) =>
                      setDrafts((d) => ({ ...d, [row.code]: e.target.value }))
                    }
                  />
                </TableCell>
                <TableCell className="text-right">
                  <div className="flex justify-end gap-1">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={!dirty || saving}
                      title={t("currencySettings.updateRate")}
                      onClick={() => onSave(row.code, draft)}
                    >
                      {t("currencySettings.saveRate")}
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      disabled={saving}
                      aria-label={t("currencySettings.remove")}
                      onClick={() => onRemove(row.code)}
                    >
                      <TrashIcon className="size-4" />
                    </Button>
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
  names,
  base,
  disabled,
  onAdd,
}: {
  options: string[];
  names: Map<string, string>;
  base?: string;
  disabled: boolean;
  onAdd: (code: string, rate: string) => void;
}) {
  const { t } = useTranslation();
  const [code, setCode] = useState<string>("");
  const [rate, setRate] = useState("");

  const submit = () => {
    if (!code || !rate) return;
    onAdd(code, rate);
    setCode("");
    setRate("");
  };

  return (
    <div className="flex flex-wrap items-end gap-2">
      <div className="flex w-56 flex-col gap-1.5">
        <Label>{t("currencySettings.code")}</Label>
        <Select value={code || undefined} onValueChange={setCode} disabled={disabled}>
          <SelectTrigger>
            <SelectValue placeholder={t("currencySettings.code")} />
          </SelectTrigger>
          <SelectContent>
            {options.map((c) => (
              <SelectItem key={c} value={c}>
                {c} — {names.get(c) ?? ""}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex flex-1 flex-col gap-1.5">
        <Label>{t("currencySettings.rate")}</Label>
        <Input
          className="tabular-nums"
          inputMode="decimal"
          placeholder={base ? `1 → ${base}` : undefined}
          value={rate}
          onChange={(e) => setRate(e.target.value)}
        />
      </div>
      <Button
        variant="outline"
        disabled={disabled || !code || !rate}
        onClick={submit}
      >
        <PlusIcon className="size-4" />
        {disabled ? t("currencySettings.adding") : t("currencySettings.add")}
      </Button>
    </div>
  );
}

export const Component = CurrencySettingsPage;
