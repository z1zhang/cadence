import { format } from "date-fns";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { minorUnits, useCurrencyDisplay } from "@/lib/currency";

/**
 * Renders an amount string + currency without going through Number.
 * When the workspace display-conversion toggle is on and a rate is
 * configured, amounts render in the base currency (original value in
 * the title tooltip).
 */
export function MoneyDisplay({
  amount,
  currency,
  className,
}: {
  amount: string;
  currency: string;
  className?: string;
}) {
  const { convert } = useCurrencyDisplay();
  const converted = convert(amount, currency);
  const shownAmount = converted ? converted.amount : amount;
  const shownCurrency = converted ? converted.currency : currency;

  const negative = shownAmount.startsWith("-");
  const raw = negative ? shownAmount.slice(1) : shownAmount;
  const [int, dec = ""] = raw.split(".");
  const grouped = int.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  // Pad to the currency's minor units so "5" renders as "5.00" (USD) and
  // JPY stays whole; extra precision is kept as-is rather than rounded.
  const decimals = minorUnits(shownCurrency);
  const frac = dec.length >= decimals ? dec : dec.padEnd(decimals, "0");
  const shown = decimals > 0 ? `${grouped}.${frac}` : grouped;
  const value = (
    <span className={className}>
      {negative ? "−" : ""}
      {shownCurrency} {shown}
    </span>
  );

  if (!converted) return value;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{value}</TooltipTrigger>
      <TooltipContent>{`${currency} ${amount}`}</TooltipContent>
    </Tooltip>
  );
}

export function DateFormat({ date }: { date: string }) {
  return <>{format(new Date(date), "yyyy-MM-dd")}</>;
}

export function BillingCycleBadge({
  interval,
  unit,
  permanent,
}: {
  interval: number;
  unit: string;
  permanent?: boolean;
}) {
  const { t } = useTranslation();
  const label = permanent
    ? t("cycle.permanent")
    : interval === 1
      ? t(`cycle.${unit}`)
      : t("cycle.every", { interval, unit: t(`unit.${unit}`, { count: interval }) });
  return <Badge variant="muted">{label}</Badge>;
}

const statusVariant: Record<string, "success" | "warning" | "default" | "muted" | "danger"> = {
  trial: "warning",
  active: "success",
  paused: "muted",
  cancelled: "danger",
  expired: "muted",
};

export function SubscriptionStatusBadge({ status }: { status: string }) {
  const { t } = useTranslation();
  return <Badge variant={statusVariant[status] ?? "default"}>{t(`status.${status}`)}</Badge>;
}
