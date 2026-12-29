import type { Subscription } from "@/lib/api-client";

/** End of all paid coverage, including cycles queued by early renewals. */
export function getPaidThroughDate(s: Subscription) {
  return s.paid_through_date ?? s.current_period_end;
}

/**
 * The date the user needs to act on next. Paused and archived subscriptions
 * have no upcoming renewal, and a cancellation scheduled at period end means
 * coverage stops instead of renewing.
 */
export function getNextRenewalDate(s: Subscription) {
  if (s.permanent || s.cancel_at_period_end) return null;
  if (s.status !== "active" && s.status !== "trial") return null;
  return getPaidThroughDate(s);
}
