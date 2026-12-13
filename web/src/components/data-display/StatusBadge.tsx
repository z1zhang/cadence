import { HandIcon, RepeatIcon } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useTranslation } from "react-i18next";

import { cn } from "@/lib/utils";

/** Semantic tint levels for status pills (blueprint §8). */
type Tone = "success" | "info" | "warning" | "danger" | "muted";

const tones: Record<Tone, { dot: string; label: string }> = {
  success: { dot: "bg-emerald-500", label: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400" },
  info: { dot: "bg-sky-500", label: "bg-sky-500/10 text-sky-700 dark:text-sky-400" },
  warning: { dot: "bg-amber-500", label: "bg-amber-500/10 text-amber-700 dark:text-amber-400" },
  danger: { dot: "bg-red-500", label: "bg-red-500/10 text-red-700 dark:text-red-400" },
  muted: { dot: "bg-zinc-400", label: "bg-zinc-500/10 text-zinc-600 dark:text-zinc-400" },
};

/** Status pill: 10%-tinted background + 6px dot. */
export function StatusBadge({
  tone,
  label,
  className,
}: {
  tone: Tone;
  label: string;
  className?: string;
}) {
  const t = tones[tone];
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-md px-2 py-0.5 text-xs font-medium whitespace-nowrap",
        t.label,
        className,
      )}
    >
      <span className={cn("size-1.5 shrink-0 rounded-full", t.dot)} aria-hidden />
      {label}
    </span>
  );
}

const statusTones: Record<string, Tone> = {
  trial: "warning",
  active: "success",
  paused: "muted",
  cancelled: "danger",
  expired: "muted",
};

/** Subscription status badge with i18n labels. */
export function SubscriptionStatusBadge({ status }: { status: string }) {
  const { t } = useTranslation();
  return (
    <StatusBadge
      tone={statusTones[status] ?? "info"}
      label={t(`status.${status}`, status)}
    />
  );
}

/**
 * Renewal-mode pill. Both modes are labelled: "auto" (recurring charge the
 * provider makes) and "manual" (you decide each period).
 */
function RenewBadge({
  tone,
  icon: Icon,
  label,
  className,
}: {
  tone: "auto" | "manual";
  icon: LucideIcon;
  label: string;
  className?: string;
}) {
  const palette =
    tone === "auto"
      ? "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400"
      : "bg-sky-500/10 text-sky-700 dark:text-sky-400";
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium whitespace-nowrap",
        palette,
        className,
      )}
    >
      <Icon className="size-3 shrink-0" aria-hidden />
      {label}
    </span>
  );
}

/** Auto-renewal: the provider charges again on each period end. */
export function AutoRenewBadge({ className }: { className?: string }) {
  const { t } = useTranslation();
  return (
    <RenewBadge tone="auto" icon={RepeatIcon} label={t("subscriptions.auto")} className={className} />
  );
}

/** Manual renewal: no auto-charge, the user decides each period. */
export function ManualRenewBadge({ className }: { className?: string }) {
  const { t } = useTranslation();
  return (
    <RenewBadge tone="manual" icon={HandIcon} label={t("subscriptions.manual")} className={className} />
  );
}
