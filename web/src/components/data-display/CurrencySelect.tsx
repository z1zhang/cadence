import { useTranslation } from "react-i18next";

import { useCurrencies, useCurrencyName, useWorkspace } from "@/lib/currency";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

/**
 * Currency picker for forms (plan §9.3 CurrencySelect): the workspace
 * base currency first, then the configured workspace currencies. A
 * value outside the list (e.g. a legacy currency) is still shown.
 */
export function CurrencySelect({
  value,
  onValueChange,
  disabled,
  "aria-invalid": ariaInvalid,
}: {
  value: string;
  onValueChange: (value: string) => void;
  disabled?: boolean;
  "aria-invalid"?: boolean;
}) {
  const { t } = useTranslation();
  const ws = useWorkspace();
  const { data, isLoading } = useCurrencies();
  const nameOf = useCurrencyName();

  const base = ws.data?.workspace.base_currency;
  const configured = (data?.currencies ?? []).map((c) => c.code);
  const codes = new Set<string>();
  if (value) codes.add(value);
  if (base) codes.add(base);
  for (const code of configured) {
    if (code) codes.add(code);
  }
  const ordered = base ? [base, ...[...codes].filter((c) => c !== base).sort()] : [...codes].sort();
  const loading = isLoading || ws.isLoading;

  return (
    <Select value={value} onValueChange={onValueChange} disabled={disabled || loading}>
      <SelectTrigger aria-invalid={ariaInvalid}>
        <SelectValue
          placeholder={loading ? t("common.loading") : t("currencySettings.select")}
        />
      </SelectTrigger>
      <SelectContent>
        {ordered.map((code) => (
          <SelectItem key={code} value={code}>
            {code}
            {nameOf(code) !== code ? (
              <span className="text-muted-foreground ml-2 text-xs">{nameOf(code)}</span>
            ) : null}
          </SelectItem>
        ))}
        {ordered.length === 0 && (
          <div className="text-muted-foreground px-2 py-1.5 text-sm">
            {t("currencySettings.emptySelect")}
          </div>
        )}
      </SelectContent>
    </Select>
  );
}
