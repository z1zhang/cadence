import createClient from "openapi-fetch";
import type { paths } from "@/api/schema";

// Session cookies are same-origin; the CSRF header is required on all
// writes (plan §5.5 v1.1).
export const api = createClient<paths>({
  baseUrl: "/api/v1",
  credentials: "same-origin",
  headers: { "X-Requested-With": "XMLHttpRequest" },
});

export type ApiError = {
  code: string;
  msg: string;
  status?: number;
  details?: Record<string, string>;
};

/** Renders a fetch/openapi-fetch error into a user-presentable string. */
export function errorText(
  err: unknown,
  fallback = "Something went wrong. Please try again.",
): string {
  if (typeof err === "object" && err !== null && "error" in err) {
    const body = (err as { error?: ApiError }).error;
    if (body?.details) {
      const first = Object.values(body.details)[0];
      if (first) return first;
    }
    if (body?.msg) return body.msg;
  }
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}

export type User = {
  id: string;
  user_name: string;
  email?: string | null;
  created_at: string;
};

export type Subscription =
  NonNullable<paths["/subscriptions"]["get"]["responses"][200]["content"]["application/json"]["subscriptions"]>[number];

export type Category =
  NonNullable<paths["/categories"]["get"]["responses"][200]["content"]["application/json"]["categories"]>[number];

export type DictionaryItem =
  NonNullable<paths["/dictionary"]["get"]["responses"][200]["content"]["application/json"]["items"]>[number];

export type Equipment =
  NonNullable<paths["/equipment"]["get"]["responses"][200]["content"]["application/json"]["equipment"]>[number];

export type EquipmentSummary =
  NonNullable<paths["/equipment"]["get"]["responses"][200]["content"]["application/json"]["summary"]>;

export type Workspace =
  NonNullable<paths["/workspaces/current"]["get"]["responses"][200]["content"]["application/json"]["workspace"]>;

export type CurrencyRow =
  NonNullable<paths["/currencies"]["get"]["responses"][200]["content"]["application/json"]["currencies"]>[number];

export type ExchangeRate =
  NonNullable<paths["/exchange-rates"]["get"]["responses"][200]["content"]["application/json"]["rates"]>[number];

export type AvailableCurrency =
  NonNullable<paths["/currencies"]["get"]["responses"][200]["content"]["application/json"]["available"]>[number];

export type Payment =
  NonNullable<paths["/payments"]["get"]["responses"][200]["content"]["application/json"]["payments"]>[number];

export type Notification =
  NonNullable<paths["/notifications"]["get"]["responses"][200]["content"]["application/json"]["notifications"]>[number];

export type ReminderRule =
  NonNullable<paths["/reminder-rules"]["get"]["responses"][200]["content"]["application/json"]["reminder_rules"]>[number];

export type DataSource =
  NonNullable<paths["/data-sources"]["get"]["responses"][200]["content"]["application/json"]["data_sources"]>[number];

export type DataSourceProvider =
  NonNullable<paths["/data-sources/providers"]["get"]["responses"][200]["content"]["application/json"]["providers"]>[number];

export type DataSourceConfigField = DataSourceProvider["config_fields"][number];

export type DataSourceTestResult =
  NonNullable<paths["/data-sources/{id}/test"]["post"]["responses"][200]["content"]["application/json"]["result"]>;

export type DataSourceSyncResult =
  NonNullable<paths["/data-sources/{id}/sync"]["post"]["responses"][200]["content"]["application/json"]["result"]>;

export type IconSearchResult =
  NonNullable<paths["/icons/search"]["get"]["responses"][200]["content"]["application/json"]["icons"]>[number];
