import type { ReactNode } from "react";
import { Cell, Pie, PieChart, ResponsiveContainer, Tooltip } from "recharts";

export type DonutDatum = {
  key: string;
  name: string;
  value: number;
  display: string;
  color: string;
};

/** Donut chart for share-of-total views; `center` renders inside the hole. */
export function DonutChart({
  data,
  center,
  height = 200,
}: {
  data: DonutDatum[];
  center?: ReactNode;
  height?: number;
}) {
  const total = data.reduce((sum, datum) => sum + datum.value, 0);

  if (total <= 0) {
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
    <div className="relative w-full" style={{ height }}>
      <ResponsiveContainer width="100%" height="100%">
        <PieChart>
          <Pie
            data={data}
            dataKey="value"
            nameKey="name"
            innerRadius="62%"
            outerRadius="88%"
            paddingAngle={2}
            strokeWidth={0}
          >
            {data.map((datum) => (
              <Cell key={datum.key} fill={datum.color} />
            ))}
          </Pie>
          <Tooltip
            contentStyle={{
              background: "var(--popover)",
              color: "var(--popover-foreground)",
              border: "1px solid var(--border)",
              borderRadius: "var(--radius-md)",
              fontSize: 12,
            }}
            formatter={(_value, _name, item) => {
              const datum = item?.payload as DonutDatum | undefined;
              return [datum?.display ?? "", datum?.name ?? ""] as [string, string];
            }}
          />
        </PieChart>
      </ResponsiveContainer>
      {center ? (
        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
          {center}
        </div>
      ) : null}
    </div>
  );
}
