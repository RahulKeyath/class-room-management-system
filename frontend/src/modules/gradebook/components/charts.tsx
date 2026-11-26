import type { ReactNode } from "react";
import {
  Area,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  ComposedChart,
  LabelList,
  Legend,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  type TooltipProps,
} from "recharts";
import type { LucideIcon } from "lucide-react";

import { Card, CardContent } from "@/components/ui/card";
import type { ModalityPerformance, PersonalTrendPoint } from "@/lib/api";
import { cn } from "@/lib/utils";
import { typeLabel } from "../lib";
import {
  FORMATS,
  REFERENCE,
  SELF,
  SURFACE,
  axis,
  legendStyle,
  legendText,
  tooltipStyle,
} from "./chart-theme";

export function KpiCard({
  icon: Icon,
  label,
  value,
  sub,
  accent,
}: {
  icon: LucideIcon;
  label: string;
  value: string;
  sub: ReactNode;
  accent: string;
}) {
  return (
    <Card className="border-border/60">
      <CardContent className="p-5">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="text-sm text-muted-foreground">{label}</p>
            <p className="mt-1 truncate text-xl font-semibold">{value}</p>
            <div className="mt-1 text-xs text-muted-foreground">{sub}</div>
          </div>
          <div
            className={cn(
              "flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-muted",
              accent,
            )}
          >
            <Icon className="h-5 w-5" />
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

export function Empty({ children }: { children: string }) {
  return (
    <div className="flex h-[280px] items-center justify-center rounded-xl border border-dashed border-border px-6 text-center text-sm text-muted-foreground">
      {children}
    </div>
  );
}

/** A score month by month, with a dashed reference line (a best, a top tenth). */
export function TrajectoryChart({
  trend,
  scoreName = "Your score",
  peakName = "Best single result",
}: {
  trend: Pick<PersonalTrendPoint, "label" | "score" | "peak_score">[];
  scoreName?: string;
  peakName?: string;
}) {
  const low = Math.min(...trend.map((t) => t.score), 100);
  // Gridlines every 10 points from just below the lowest score
  const floor = Math.max(0, Math.floor((low - 5) / 10) * 10);
  const ticks = Array.from(
    { length: (100 - floor) / 10 + 1 },
    (_, i) => floor + i * 10,
  );
  const last = trend.length - 1;
  return (
    <ResponsiveContainer width="100%" height={280}>
      <ComposedChart
        data={trend}
        margin={{ top: 20, right: 24, left: -8, bottom: 0 }}
      >
        <CartesianGrid stroke="var(--border)" vertical={false} />
        <XAxis dataKey="label" {...axis} tickLine={false} />
        <YAxis
          {...axis}
          tickLine={false}
          domain={[floor, 100]}
          ticks={ticks}
          unit="%"
        />
        <Tooltip
          {...tooltipStyle}
          cursor={{ stroke: "var(--muted-foreground)" }}
        />
        <Legend wrapperStyle={legendStyle} formatter={legendText} />
        <Area
          isAnimationActive={false}
          type="monotone"
          dataKey="score"
          name={scoreName}
          stroke={SELF}
          strokeWidth={2}
          fill={SELF}
          fillOpacity={0.1}
          dot={{ r: 4, fill: SELF, stroke: SURFACE, strokeWidth: 2 }}
          activeDot={{ r: 6, stroke: SURFACE, strokeWidth: 2 }}
        >
          {/* Only the latest month is labelled; the tooltip carries the rest */}
          <LabelList
            dataKey="score"
            content={({ x, y, value, index }) =>
              index === last ? (
                <text
                  x={Number(x)}
                  y={Number(y) - 12}
                  textAnchor="middle"
                  fill="var(--foreground)"
                  fontSize={12}
                  fontWeight={600}
                >
                  {value}%
                </text>
              ) : null
            }
          />
        </Area>
        <Line
          isAnimationActive={false}
          type="monotone"
          dataKey="peak_score"
          name={peakName}
          stroke={REFERENCE}
          strokeWidth={1.5}
          strokeDasharray="4 4"
          dot={false}
          activeDot={{ r: 4, fill: REFERENCE, stroke: SURFACE, strokeWidth: 2 }}
        />
      </ComposedChart>
    </ResponsiveContainer>
  );
}

type FormatDatum = ModalityPerformance & { label: string };

function FormatTooltip({ active, payload }: TooltipProps<number, string>) {
  if (!active || !payload?.length) return null;
  const f = payload[0].payload as FormatDatum;
  return (
    <div className="rounded-lg border border-border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-sm">
      <p className="font-semibold">
        {typeLabel(f.assessment_type)} · {f.learning_style}
      </p>
      <p className="mt-1 tabular-nums">
        Average {f.average_score}% · best {f.highest_score}%
      </p>
      <p className="text-muted-foreground">
        {f.assessment_count} {f.assessment_count === 1 ? "result" : "results"}
      </p>
    </div>
  );
}

export function ModalityChart({ formats }: { formats: ModalityPerformance[] }) {
  const data: FormatDatum[] = formats.map((f) => ({
    ...f,
    label: FORMATS[f.assessment_type]?.short ?? f.assessment_type,
  }));
  // Formats come best first; every format sharing the best average is highlighted
  const best = data[0]?.average_score;
  return (
    <ResponsiveContainer width="100%" height={280}>
      <BarChart data={data} margin={{ top: 20, right: 8, left: -8, bottom: 0 }}>
        <CartesianGrid stroke="var(--border)" vertical={false} />
        <XAxis dataKey="label" {...axis} tickLine={false} interval={0} />
        <YAxis
          {...axis}
          tickLine={false}
          domain={[0, 100]}
          ticks={[0, 20, 40, 60, 80, 100]}
          unit="%"
        />
        <Tooltip
          content={<FormatTooltip />}
          cursor={{ fill: "var(--muted)", opacity: 0.5 }}
        />
        <Bar
          isAnimationActive={false}
          dataKey="average_score"
          name="Average"
          radius={[4, 4, 0, 0]}
          maxBarSize={24}
        >
          {data.map((f) => (
            <Cell
              key={f.assessment_type}
              fill={f.average_score === best ? SELF : REFERENCE}
            />
          ))}
          <LabelList
            dataKey="average_score"
            position="top"
            formatter={(v: number) => `${v}%`}
            fill="var(--foreground)"
            fontSize={12}
          />
        </Bar>
      </BarChart>
    </ResponsiveContainer>
  );
}
