import { addDays, addMonths, format, isValid, parseISO } from "date-fns";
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

/**
 * Default next billing period: start at the current renewal date (the end of
 * all paid coverage) and add one standard cycle. Future periods deliberately
 * continue from the actual date instead of an anchor, matching the backend.
 */
export function getDefaultRenewalPeriod(s: Subscription) {
  const coverageEnd = getPaidThroughDate(s);
  if (!coverageEnd) return null;
  const start = parseISO(coverageEnd.slice(0, 10));
  if (!isValid(start)) return null;

  let end: Date;
  switch (s.billing_unit) {
    case "day":
      end = addDays(start, s.billing_interval);
      break;
    case "week":
      end = addDays(start, 7 * s.billing_interval);
      break;
    case "month":
      end = addMonths(start, s.billing_interval);
      break;
    case "year":
      end = addMonths(start, 12 * s.billing_interval);
      break;
  }
  return {
    start: format(start, "yyyy-MM-dd"),
    end: format(end, "yyyy-MM-dd"),
  };
}
