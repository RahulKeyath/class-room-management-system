import { useId } from "react";
import {
  Area,
  Bar,
  BarChart,
  CartesianGrid,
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

import {
  REFERENCE,
  SELF,
  SURFACE,
  axis,
  legendStyle,
  legendText,
  tooltipStyle,
} from "@/modules/gradebook/components/chart-theme";

export interface TrendPoint {
  label: string;
  primary: number;
  reference: number;
}

/**
 * A score month by month: the series in the accent with a soft wash beneath,
 * and a dashed neutral reference (a best result, the top tenth). Two series,
 * so a legend; only the latest value is labelled, the tooltip carries the
 * rest, and a visually hidden table gives every value to screen readers.
 */
export function ScoreTrendChart({
  data,
  primaryName,
  referenceName,
  caption,
  height = 260,
}: {
  data: TrendPoint[];
  primaryName: string;
  referenceName: string;
  caption: string;
  height?: number;
}) {
  const gradientId = `trend-${useId().replace(/:/g, "")}`;
  const low = Math.min(
    ...data.map((d) => Math.min(d.primary, d.reference)),
    100,
  );
  // Gridlines every 10 points from just below the lowest value
  const floor = Math.max(0, Math.floor((low - 5) / 10) * 10);
  const ticks = Array.from(
    { length: (100 - floor) / 10 + 1 },
    (_, i) => floor + i * 10,
  );
  const last = data.length - 1;
  return (
    <figure>
      <ResponsiveContainer width="100%" height={height}>
        <ComposedChart
          data={data}
          margin={{ top: 20, right: 16, left: 0, bottom: 0 }}
        >
          <defs>
            <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
              <stop
                offset="0%"
                style={{ stopColor: SELF, stopOpacity: 0.18 }}
              />
              <stop offset="100%" style={{ stopColor: SELF, stopOpacity: 0 }} />
            </linearGradient>
          </defs>
          <CartesianGrid stroke="var(--border)" vertical={false} />
          <XAxis dataKey="label" {...axis} tickLine={false} minTickGap={12} />
          <YAxis
            {...axis}
            tickLine={false}
            axisLine={false}
            domain={[floor, 100]}
            ticks={ticks}
            unit="%"
            width={48}
          />
          <Tooltip
            {...tooltipStyle}
            cursor={{ stroke: "var(--muted-foreground)", strokeWidth: 1 }}
          />
          <Legend
            wrapperStyle={legendStyle}
            formatter={legendText}
            iconType="plainline"
          />
          <Area
            isAnimationActive={false}
            type="monotone"
            dataKey="primary"
            name={primaryName}
            stroke={SELF}
            strokeWidth={2}
            strokeLinecap="round"
            strokeLinejoin="round"
            fill={`url(#${gradientId})`}
            dot={{ r: 4, fill: SELF, stroke: SURFACE, strokeWidth: 2 }}
            activeDot={{ r: 6, fill: SELF, stroke: SURFACE, strokeWidth: 2 }}
          >
            <LabelList
              dataKey="primary"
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
            dataKey="reference"
            name={referenceName}
            stroke={REFERENCE}
            strokeWidth={1.5}
            strokeDasharray="4 4"
            dot={false}
            activeDot={{
              r: 4,
              fill: REFERENCE,
              stroke: SURFACE,
              strokeWidth: 2,
            }}
          />
        </ComposedChart>
      </ResponsiveContainer>
      <div className="sr-only">
        <table>
          <caption>{caption}</caption>
          <thead>
            <tr>
              <th scope="col">Month</th>
              <th scope="col">{primaryName}</th>
              <th scope="col">{referenceName}</th>
            </tr>
          </thead>
          <tbody>
            {data.map((d) => (
              <tr key={d.label}>
                <th scope="row">{d.label}</th>
                <td>{d.primary}%</td>
                <td>{d.reference}%</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </figure>
  );
}

export interface AssessmentBarDatum {
  id: number;
  label: string; // short, for the axis: the course code
  title: string;
  course: string;
  className: string;
  average: number;
  graded: number;
  students: number;
}

function AssessmentTooltip({ active, payload }: TooltipProps<number, string>) {
  if (!active || !payload?.length) return null;
  const d = payload[0].payload as AssessmentBarDatum;
  return (
    <div className="rounded-lg border border-border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-sm">
      <p className="font-semibold">{d.title}</p>
      <p className="text-muted-foreground">
        {d.course} · {d.className}
      </p>
      <p className="mt-1 tabular-nums">
        Class average {d.average}% · {d.graded}/{d.students} graded
      </p>
    </div>
  );
}

/**
 * The class average of recent assessments, oldest to newest. One series, so
 * no legend: the card's title names it. The newest bar carries its value.
 */
export function AssessmentAveragesChart({
  data,
  height = 260,
}: {
  data: AssessmentBarDatum[];
  height?: number;
}) {
  const last = data.length - 1;
  return (
    <figure>
      <ResponsiveContainer width="100%" height={height}>
        <BarChart
          data={data}
          margin={{ top: 20, right: 8, left: 0, bottom: 0 }}
          barCategoryGap="20%"
        >
          <CartesianGrid stroke="var(--border)" vertical={false} />
          <XAxis dataKey="label" {...axis} tickLine={false} interval={0} />
          <YAxis
            {...axis}
            tickLine={false}
            axisLine={false}
            domain={[0, 100]}
            ticks={[0, 25, 50, 75, 100]}
            unit="%"
            width={48}
          />
          <Tooltip
            content={<AssessmentTooltip />}
            cursor={{ fill: "var(--muted)", opacity: 0.5 }}
          />
          <Bar
            isAnimationActive={false}
            dataKey="average"
            name="Class average"
            fill={SELF}
            maxBarSize={24}
            radius={[4, 4, 0, 0]}
          >
            <LabelList
              dataKey="average"
              content={({ x, y, width, value, index }) =>
                index === last ? (
                  <text
                    x={Number(x) + Number(width) / 2}
                    y={Number(y) - 8}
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
          </Bar>
        </BarChart>
      </ResponsiveContainer>
      <div className="sr-only">
        <table>
          <caption>Class average of recent assessments</caption>
          <thead>
            <tr>
              <th scope="col">Assessment</th>
              <th scope="col">Class</th>
              <th scope="col">Average</th>
            </tr>
          </thead>
          <tbody>
            {data.map((d) => (
              <tr key={d.id}>
                <th scope="row">
                  {d.course} · {d.title}
                </th>
                <td>{d.className}</td>
                <td>{d.average}%</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </figure>
  );
}
