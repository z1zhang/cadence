import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";

import {
  api,
  type AvailableCurrency,
  type CurrencyRow,
  type ExchangeRate,
  type Workspace,
} from "@/lib/api-client";

// Workspace currency configuration + display conversion (plan §4.7).
//
// ONE rate concept: exchange_rates is a dated, append-only history.
// Display conversion uses the latest recorded rate per currency;
// payment snapshots (server-side) use the latest rate on or before the
// payment date. Conversion is DISPLAY-only and computed exactly
// (BigInt, no float).

export function useWorkspace() {
  return useQuery({
    queryKey: ["workspace"],
    queryFn: async () => {
      const { data, error } = await api.GET("/workspaces/current");
      if (error) throw error;
      return data as { workspace: Workspace; role: string };
    },
  });
}

export function useCurrencies() {
  return useQuery({
    queryKey: ["currencies"],
    queryFn: async () => {
      const { data, error } = await api.GET("/currencies");
      if (error) throw error;
      return data as { currencies: CurrencyRow[]; available: AvailableCurrency[] };
    },
  });
}

/**
 * Localized ISO 4217 display name for the active UI language
 * (Intl.DisplayNames). Falls back to the code when the runtime cannot
 * name it, so callers can compare `nameOf(code) !== code`.
 */
export function useCurrencyName() {
  const { i18n } = useTranslation();
  return useMemo(() => {
    let display: Intl.DisplayNames | undefined;
    try {
      display = new Intl.DisplayNames([i18n.language], { type: "currency" });
    } catch {
      display = undefined;
    }
    return (code: string): string => {
      if (!display) return code;
      try {
        return display.of(code) ?? code;
      } catch {
        return code;
      }
    };
  }, [i18n.language]);
}

/** Latest recorded rate per currency against the workspace base. */
export function useExchangeRates() {
  return useQuery({
    queryKey: ["exchange-rates"],
    queryFn: async () => {
      const { data, error } = await api.GET("/exchange-rates");
      if (error) throw error;
      return data as { rates: ExchangeRate[]; base_currency: string };
    },
  });
}

/** ISO 4217 minor units for display rounding (mirror of pkg/money). */
const MINOR_UNITS: Record<string, number> = {
  BHD: 3, IQD: 3, JOD: 3, KWD: 3, LYD: 3, OMR: 3, TND: 3,
  BIF: 0, CLP: 0, DJF: 0, GNF: 0, ISK: 0, JPY: 0, KMF: 0,
  KRW: 0, PYG: 0, RWF: 0, UGX: 0, VND: 0, VUV: 0, XAF: 0,
  XOF: 0, XPF: 0,
};

export function minorUnits(code: string): number {
  return MINOR_UNITS[code] ?? 2;
}

interface ParsedDecimal {
  neg: boolean;
  digits: bigint; // integer magnitude
  scale: number;
}

function parseDecimal(s: string): ParsedDecimal {
  const t = s.trim();
  let neg = false;
  let rest = t;
  if (rest.startsWith("-")) {
    neg = true;
    rest = rest.slice(1);
  }
  const [int = "0", frac = ""] = rest.split(".");
  return { neg, digits: BigInt((int || "0") + frac || "0"), scale: frac.length };
}

/**
 * Exact decimal multiplication (BigInt, no Number) rounded half-up for
 * display at `decimals` places. "289.00" * "0.92" -> "265.88".
 */
export function mulDecimal(a: string, b: string, decimals = 2): string {
  const A = parseDecimal(a);
  const B = parseDecimal(b);
  const mag = A.digits * B.digits;
  const scale = A.scale + B.scale;

  let value = mag;
  let valueScale = scale;
  if (scale > decimals) {
    const drop = 10n ** BigInt(scale - decimals);
    const q = mag / drop;
    const rem = mag % drop;
    value = rem * 2n >= drop ? q + 1n : q;
    valueScale = decimals;
  }

  const neg = A.neg !== B.neg && value !== 0n;
  const digits = value.toString().padStart(valueScale + 1, "0");
  const int = valueScale > 0 ? digits.slice(0, -valueScale) : digits;
  const frac = valueScale > 0 ? "." + digits.slice(-valueScale) : "";
  return (neg ? "-" : "") + (int || "0") + frac;
}

/**
 * Exact decimal sum (BigInt, no Number). Values may use different scales;
 * the result keeps the largest scale so no precision is lost.
 */
export function sumDecimals(values: string[]): string {
  if (values.length === 0) return "0";
  const parsed = values.map(parseDecimal);
  const scale = Math.max(...parsed.map((value) => value.scale));
  let total = 0n;
  for (const value of parsed) {
    const magnitude = value.digits * 10n ** BigInt(scale - value.scale);
    total += value.neg ? -magnitude : magnitude;
  }
  const neg = total < 0n;
  let digits = (neg ? -total : total).toString();
  if (scale === 0) return (neg ? "-" : "") + digits;
  digits = digits.padStart(scale + 1, "0");
  return `${neg ? "-" : ""}${digits.slice(0, -scale)}.${digits.slice(-scale)}`;
}

export interface ConvertedMoney {
  amount: string;
  currency: string;
}

/**
 * Global display conversion: when the workspace toggle is on and a rate
 * is recorded, amounts render in the base currency; otherwise they
 * render in their original currency.
 */
export function useCurrencyDisplay() {
  const ws = useWorkspace();
  const ratesQuery = useExchangeRates();

  const base = ws.data?.workspace.base_currency;
  const enabled = ws.data?.workspace.display_converted === true;
  const rates = useMemo(() => {
    const m: Record<string, string> = {};
    for (const r of ratesQuery.data?.rates ?? []) m[r.quote_currency] = r.rate;
    return m;
  }, [ratesQuery.data]);

  return {
    base,
    enabled,
    codes: useMemo(
      () =>
        base
          ? [base, ...Object.keys(rates).filter((c) => c !== base).sort()]
          : Object.keys(rates).sort(),
      [base, rates],
    ),
    /** Returns converted values, or null when conversion is off/unavailable. */
    convert(amount: string, from: string): ConvertedMoney | null {
      if (!enabled || !base || from === base) return null;
      const rate = rates[from];
      if (!rate) return null;
      return { amount: mulDecimal(amount, rate, minorUnits(base)), currency: base };
    },
  };
}
