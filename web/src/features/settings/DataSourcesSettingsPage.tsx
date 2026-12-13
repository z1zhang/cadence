import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { ActivityIcon, RefreshCwIcon } from "lucide-react";

import {
  api,
  errorText,
  type DataSource,
  type DataSourceConfigField,
  type DataSourceProvider,
} from "@/lib/api-client";
import { useWorkspace } from "@/lib/currency";
import {
  useDataSourceProviders,
  useDataSources,
  type DataSourceKind,
} from "@/lib/datasources";
import { DateFormat } from "@/components/data-display/money";
import { ErrorState } from "@/components/feedback/ErrorState";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";

// Data sources (exchange rates + icons): the set of drivers is fixed by
// the running server, so the page renders one card per registered
// provider and configures it in place — no add/remove. One source per
// kind can be enabled at a time; the server enforces the same rule.
export function DataSourcesSection() {
  const { t } = useTranslation();

  return (
    <div className="flex flex-col gap-6">
      <DataSourceCard
        kind="exchange_rate"
        title={t("dataSources.exchangeTitle")}
        description={t("dataSources.exchangeDesc")}
      />
      <DataSourceCard
        kind="icon"
        title={t("dataSources.iconTitle")}
        description={t("dataSources.iconDesc")}
      />
    </div>
  );
}

function DataSourceCard({
  kind,
  title,
  description,
}: {
  kind: DataSourceKind;
  title: string;
  description: string;
}) {
  const { t } = useTranslation();
  const ws = useWorkspace();
  const sources = useDataSources(kind);
  const providers = useDataSourceProviders(kind);

  const canWrite = ws.data?.role === "owner" || ws.data?.role === "admin";

  if (sources.isError || providers.isError) {
    return (
      <ErrorState
        message={errorText(sources.error ?? providers.error)}
        onRetry={() => {
          if (sources.isError) void sources.refetch();
          if (providers.isError) void providers.refetch();
        }}
      />
    );
  }

  // At most one row per driver is shown; an enabled row wins if older
  // duplicates exist (the previous UI allowed custom names).
  const byDriver = new Map<string, DataSource>();
  for (const row of sources.data ?? []) {
    const existing = byDriver.get(row.driver);
    if (!existing || (row.enabled && !existing.enabled)) byDriver.set(row.driver, row);
  }

  const list = providers.data ?? [];

  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {!canWrite && (
          <p className="text-muted-foreground text-xs">{t("dataSources.memberHint")}</p>
        )}
        {sources.isPending || providers.isPending ? (
          <div className="text-muted-foreground rounded-md border border-dashed p-6 text-center text-sm">
            {t("common.loading")}
          </div>
        ) : list.length === 0 ? (
          <div className="text-muted-foreground rounded-md border border-dashed p-6 text-center text-sm">
            {t("dataSources.empty")}
          </div>
        ) : (
          list.map((provider) => (
            <ProviderCard
              key={provider.driver}
              kind={kind}
              provider={provider}
              source={byDriver.get(provider.driver)}
              canWrite={canWrite}
            />
          ))
        )}
      </CardContent>
    </Card>
  );
}

/** Inline configuration for one registered driver. */
function ProviderCard({
  kind,
  provider,
  source,
  canWrite,
}: {
  kind: DataSourceKind;
  provider: DataSourceProvider;
  source?: DataSource;
  canWrite: boolean;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const [config, setConfig] = useState<Record<string, string>>(() => {
    const values: Record<string, string> = {};
    for (const f of provider.config_fields) {
      if (f.secret) continue;
      const stored = source?.config?.[f.key];
      values[f.key] =
        stored !== undefined && stored !== null ? String(stored) : (f.default ?? "");
    }
    return values;
  });
  const [secret, setSecret] = useState("");

  const enabled = source?.enabled ?? false;
  const needsSecret = provider.requires_secret && !source?.has_secret && secret.trim() === "";

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["data-sources", kind] });
  };

  const configBody = () => {
    const out: Record<string, string> = {};
    for (const f of provider.config_fields) {
      if (f.secret) continue;
      const value = (config[f.key] ?? "").trim();
      if (value !== "") out[f.key] = value;
    }
    return out;
  };

  const save = useMutation({
    mutationFn: async () => {
      const body = {
        config: configBody(),
        ...(secret.trim() !== "" ? { secret: secret.trim() } : {}),
      };
      if (source) {
        const { error } = await api.PATCH("/data-sources/{id}", {
          params: { path: { id: source.id } },
          body,
        });
        if (error) throw error;
        return;
      }
      const { error } = await api.POST("/data-sources", {
        body: { kind, driver: provider.driver, name: provider.name, ...body },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      setSecret("");
      invalidate();
      toast.success(t("dataSources.configSaved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const toggle = useMutation({
    mutationFn: async () => {
      if (source) {
        const path = source.enabled
          ? "/data-sources/{id}/disable"
          : "/data-sources/{id}/enable";
        const { error } = await api.POST(path, {
          params: { path: { id: source.id } },
        });
        if (error) throw error;
        return;
      }
      // First enable: persist the values currently on screen, then turn
      // the freshly created source on.
      const { data, error } = await api.POST("/data-sources", {
        body: {
          kind,
          driver: provider.driver,
          name: provider.name,
          config: configBody(),
          ...(secret.trim() !== "" ? { secret: secret.trim() } : {}),
        },
      });
      if (error) throw error;
      const id = data?.data_source?.id;
      if (!id) throw new Error("data source id missing");
      const { error: enableErr } = await api.POST("/data-sources/{id}/enable", {
        params: { path: { id } },
      });
      if (enableErr) throw enableErr;
    },
    onSuccess: () => {
      setSecret("");
      invalidate();
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const test = useMutation({
    mutationFn: async () => {
      if (!source) throw new Error("save the configuration first");
      // Probe the values currently on screen, not the saved ones.
      const { data, error } = await api.POST("/data-sources/{id}/test", {
        params: { path: { id: source.id } },
        body: {
          config: configBody(),
          ...(secret.trim() !== "" ? { secret: secret.trim() } : {}),
        },
      });
      if (error) throw error;
      if (!data?.result) throw new Error("empty response");
      return data.result;
    },
    onSuccess: (result) => {
      if (result.ok) {
        toast.success(t("dataSources.testOk", { ms: result.latency_ms }));
      } else {
        toast.error(t("dataSources.testFailed", { message: result.message }));
      }
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const sync = useMutation({
    mutationFn: async () => {
      if (!source) throw new Error("save the configuration first");
      const { data, error } = await api.POST("/data-sources/{id}/sync", {
        params: { path: { id: source.id } },
      });
      if (error) throw error;
      if (!data?.result) throw new Error("empty response");
      return data.result;
    },
    onSuccess: (result) => {
      // A sync that writes nothing is not a failure, but it is not success
      // either: the source only fetches the currencies already configured.
      if (result.rates === 0) {
        toast.info(t("dataSources.syncNothing"));
      } else {
        toast.success(t("dataSources.syncOk", { count: result.rates }));
      }
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["exchange-rates"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const busy = save.isPending || toggle.isPending || test.isPending || sync.isPending;

  const field = (f: DataSourceConfigField) => {
    if (f.secret) return null;
    const id = `cfg-${provider.driver}-${f.key}`;
    return (
      <div key={f.key} className="flex flex-col gap-2">
        <Label htmlFor={id}>
          {t(`dataSources.fields.${f.key}`, { defaultValue: f.label })}
        </Label>
        <Input
          id={id}
          type={f.type === "number" ? "number" : "text"}
          placeholder={f.placeholder || f.default}
          value={config[f.key] ?? ""}
          disabled={!canWrite || busy}
          onChange={(e) => setConfig((c) => ({ ...c, [f.key]: e.target.value }))}
        />
        {f.help ? <p className="text-muted-foreground text-xs">{f.help}</p> : null}
      </div>
    );
  };

  return (
    <div className="flex flex-col gap-3 rounded-md border p-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-sm font-medium">{provider.name}</span>
            <Badge variant={enabled ? "success" : "muted"}>
              {enabled ? t("dataSources.enabled") : t("dataSources.disabled")}
            </Badge>
            {source?.last_sync_status === "failed" && source.last_sync_error ? (
              <Tooltip>
                <TooltipTrigger asChild>
                  <Badge variant="danger">{t("dataSources.lastStatusFailed")}</Badge>
                </TooltipTrigger>
                <TooltipContent>{source.last_sync_error}</TooltipContent>
              </Tooltip>
            ) : null}
          </div>
          <p className="text-muted-foreground text-xs">
            {t(`dataSources.providerDescriptions.${provider.driver}`, {
              defaultValue: provider.description,
            })}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <Switch
            checked={enabled}
            disabled={!canWrite || busy || needsSecret}
            aria-label={enabled ? t("dataSources.disable") : t("dataSources.enable")}
            onCheckedChange={() => toggle.mutate()}
          />
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={!canWrite || !source || busy}
                aria-label={t("dataSources.test")}
                onClick={() => test.mutate()}
              >
                <ActivityIcon className="size-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{t("dataSources.test")}</TooltipContent>
          </Tooltip>
          {kind === "exchange_rate" && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={!canWrite || !enabled || busy}
                  aria-label={t("dataSources.sync")}
                  onClick={() => sync.mutate()}
                >
                  <RefreshCwIcon className={sync.isPending ? "size-4 animate-spin" : "size-4"} />
                </Button>
              </TooltipTrigger>
              <TooltipContent>{t("dataSources.sync")}</TooltipContent>
            </Tooltip>
          )}
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        {provider.config_fields.map(field)}
        {provider.requires_secret ? (
          <div className="flex flex-col gap-2">
            <Label htmlFor={`secret-${provider.driver}`}>{t("dataSources.secret")}</Label>
            <Input
              id={`secret-${provider.driver}`}
              type="password"
              autoComplete="new-password"
              placeholder={
                source?.has_secret
                  ? t("dataSources.secretKeep")
                  : t("dataSources.secretPlaceholder")
              }
              value={secret}
              disabled={!canWrite || busy}
              onChange={(e) => setSecret(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">{t("dataSources.secretHint")}</p>
          </div>
        ) : null}
      </div>

      {source?.last_sync_status === "failed" && source.last_sync_error ? (
        <Tooltip>
          <TooltipTrigger asChild>
            <p className="text-destructive truncate text-xs">{source.last_sync_error}</p>
          </TooltipTrigger>
          <TooltipContent className="max-w-sm whitespace-normal">
            {source.last_sync_error}
          </TooltipContent>
        </Tooltip>
      ) : null}

      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <p className="text-muted-foreground text-xs">
          {!source
            ? t("dataSources.notConfigured")
            : kind === "exchange_rate"
              ? (
                  <>
                    {t("dataSources.lastSync")}{" "}
                    {source.last_sync_at ? (
                      <DateFormat date={source.last_sync_at} />
                    ) : (
                      t("dataSources.neverSynced")
                    )}
                    {source.sync_failures > 0
                      ? ` · ${t("dataSources.failures", { count: source.sync_failures })}`
                      : null}
                  </>
                )
              : null}
        </p>
        <Button
          size="sm"
          variant="outline"
          disabled={!canWrite || busy || needsSecret}
          onClick={() => save.mutate()}
        >
          {t("dataSources.saveConfig")}
        </Button>
      </div>
    </div>
  );
}