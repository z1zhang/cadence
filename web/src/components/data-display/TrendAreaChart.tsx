import { useId } from "react";
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

export type TrendPoint = { label: string; value: number; display: string };

/** 12-month area series with a gradient fill (spending trend). */
export function TrendAreaChart({
  data,
  colorToken = "var(--color-chart-1)",
  height = 220,
  tickFormatter,
}: {
  data: TrendPoint[];
  colorToken?: string;
  height?: number;
  tickFormatter?: (label: string) => string;
}) {
  const gradientId = useId().replace(/[^a-zA-Z0-9_-]/g, "");

  if (data.length === 0) {
    return (
      <div
        className="text-muted-foreground flex items-center justify-center text-sm"
        style={{ height }}
      >
        —
      </div>
    );
  }

  return (
    <div style={{ height }} className="w-full">
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={data} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
          <defs>
            <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor={colorToken} stopOpacity={0.32} />
              <stop offset="100%" stopColor={colorToken} stopOpacity={0.02} />
            </linearGradient>
          </defs>
          <CartesianGrid vertical={false} strokeDasharray="3 3" stroke="var(--border)" />
          <XAxis
            dataKey="label"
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
            cursor={{ stroke: "var(--border)" }}
            contentStyle={{
              background: "var(--popover)",
              color: "var(--popover-foreground)",
              border: "1px solid var(--border)",
              borderRadius: "var(--radius-md)",
              fontSize: 12,
            }}
            formatter={(_value, _name, item) => {
              const point = item?.payload as TrendPoint | undefined;
              return [point?.display ?? "", ""] as [string, string];
            }}
          />
          <Area
            type="monotone"
            dataKey="value"
            stroke={colorToken}
            strokeWidth={2}
            fill={`url(#${gradientId})`}
            activeDot={{ r: 3 }}
          />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  );
}
