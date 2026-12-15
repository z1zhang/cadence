import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

export type ForecastCurrency = { code: string; color: string };
export type ForecastMonth = {
  month: string;
  byCurrency: Record<string, number>;
  raw: Record<string, string>;
};

/** Stacked monthly bars, one stack segment per currency. */
export function ForecastChart({
  data,
  currencies,
  height = 200,
  tickFormatter,
}: {
  data: ForecastMonth[];
  currencies: ForecastCurrency[];
  height?: number;
  tickFormatter?: (label: string) => string;
}) {
  const hasData = data.some((point) =>
    currencies.some((currency) => (point.byCurrency[currency.code] ?? 0) > 0),
  );

  if (!hasData) {
    return (
      <div
        className="text-muted-foreground flex items-center justify-center text-sm"
        style={{ height }}
      >
        —
      </div>
    );
  }

  const rows = data.map((point) => ({
    ...point.byCurrency,
    month: point.month,
    raw: point.raw,
  }));

  return (
    <div className="flex flex-col gap-2">
      <div style={{ height }} className="w-full">
        <ResponsiveContainer width="100%" height="100%">
          <BarChart data={rows} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
            <CartesianGrid vertical={false} strokeDasharray="3 3" stroke="var(--border)" />
            <XAxis
              dataKey="month"
              tickLine={false}
              axisLine={false}
              tickMargin={8}
              fontSize={11}
              stroke="var(--muted-foreground)"
              tickFormatter={tickFormatter}
            />
            <YAxis
              tickLine={false}
              axisLine={false}
              width={48}
              fontSize={11}
              stroke="var(--muted-foreground)"
            />
            <Tooltip
              cursor={{ fill: "var(--accent)" }}
              contentStyle={{
                background: "var(--popover)",
                color: "var(--popover-foreground)",
                border: "1px solid var(--border)",
                borderRadius: "var(--radius-md)",
                fontSize: 12,
              }}
              formatter={(value, name, item) => {
                const row = item?.payload as { raw?: Record<string, string> } | undefined;
                const raw = row?.raw?.[String(name)];
                return [raw ?? String(value), String(name)] as [string, string];
              }}
            />
            {currencies.map((currency, index) => (
              <Bar
                key={currency.code}
                dataKey={currency.code}
                name={currency.code}
                stackId="forecast"
                fill={currency.color}
                radius={index === currencies.length - 1 ? [4, 4, 0, 0] : 0}
                maxBarSize={28}
              />
            ))}
          </BarChart>
        </ResponsiveContainer>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        {currencies.map((currency) => (
          <span key={currency.code} className="text-muted-foreground flex items-center gap-1.5">
            <span
              className="size-2 rounded-full"
              style={{ backgroundColor: currency.color }}
              aria-hidden
            />
            {currency.code}
          </span>
        ))}
      </div>
    </div>
  );
}
