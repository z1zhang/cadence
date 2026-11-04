import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

/** 12-month bar series (actual or forecast). Values are display
 *  numbers assembled by the caller; tooltips keep full context. */
export function MonthChart({
  data,
  colorToken,
  height = 220,
}: {
  data: { month: string; value: number; label: string }[];
  colorToken: string;
  height?: number;
}) {
  if (data.length === 0) {
    return <div className="text-muted-foreground flex items-center justify-center text-sm" style={{ height }}>—</div>;
  }
  return (
    <div style={{ height }} className="w-full">
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
          <CartesianGrid vertical={false} strokeDasharray="3 3" stroke="var(--border)" />
          <XAxis
            dataKey="month"
            tickLine={false}
            axisLine={false}
            tickMargin={8}
            fontSize={11}
            stroke="var(--muted-foreground)"
            tickFormatter={(v: string) => v.slice(2)}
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
            formatter={(value) => [String(value), ""] as [string, string]}
          />
          <Bar dataKey="value" fill={colorToken} radius={[4, 4, 0, 0]} maxBarSize={28} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}
