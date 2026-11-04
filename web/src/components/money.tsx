import { formatDistanceToNow, format } from "date-fns";
import { useTranslation } from "react-i18next";

import { Badge } from "./ui";

/** Renders an amount string + currency without going through Number. */
export function MoneyDisplay({
  amount,
  currency,
  className,
}: {
  amount: string;
  currency: string;
  className?: string;
}) {
  // Group the integer part only; keep the decimals verbatim (string
  // math, no float rounding).
  const negative = amount.startsWith("-");
  const raw = negative ? amount.slice(1) : amount;
  const [int, dec] = raw.split(".");
  const grouped = int.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  const shown = dec ? `${grouped}.${dec}` : grouped;
  return (
    <span className={className}>
      {negative ? "−" : ""}
      {currency} {shown}
    </span>
  );
}

export function DateFormat({ date }: { date: string }) {
  return <>{format(new Date(date), "yyyy-MM-dd")}</>;
}

export function DateFromNow({ date }: { date: string }) {
  return <>{formatDistanceToNow(new Date(date), { addSuffix: true })}</>;
}

export function BillingCycleBadge({ interval, unit }: { interval: number; unit: string }) {
  const { t } = useTranslation();
  const label =
    interval === 1 ? t(`cycle.${unit}`) : t("cycle.every", { interval, unit: t(`cycle.${unit}`) });
  return <Badge tone="muted">{label}</Badge>;
}

const statusTone: Record<string, "success" | "warning" | "default" | "muted" | "danger"> = {
  trial: "warning",
  active: "success",
  paused: "muted",
  cancelled: "danger",
  expired: "muted",
};

export function SubscriptionStatusBadge({ status }: { status: string }) {
  const { t } = useTranslation();
  return <Badge tone={statusTone[status] ?? "default"}>{t(`status.${status}`)}</Badge>;
}

