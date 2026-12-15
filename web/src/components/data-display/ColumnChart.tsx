import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

export type ColumnPoint = { label: string; value: number; display: string };

/** Vertical bar chart for short bucket labels (age, acquisitions, ...). */
export function ColumnChart({
  data,
  colorToken = "var(--color-chart-2)",
  height = 200,
  allowDecimals = false,
}: {
  data: ColumnPoint[];
  colorToken?: string;
  height?: number;
  allowDecimals?: boolean;
}) {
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
        <BarChart data={data} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
          <CartesianGrid vertical={false} strokeDasharray="3 3" stroke="var(--border)" />
          <XAxis
            dataKey="label"
            tickLine={false}
            axisLine={false}
            tickMargin={8}
            fontSize={10}
            stroke="var(--muted-foreground)"
          />
          <YAxis
            tickLine={false}
            axisLine={false}
            width={32}
            fontSize={11}
            stroke="var(--muted-foreground)"
            allowDecimals={allowDecimals}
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
            formatter={(_value, _name, item) => {
              const point = item?.payload as ColumnPoint | undefined;
              return [point?.display ?? "", ""] as [string, string];
            }}
          />
          <Bar dataKey="value" fill={colorToken} radius={[4, 4, 0, 0]} maxBarSize={34} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}
