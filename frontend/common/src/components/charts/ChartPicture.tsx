// The picture of a chart, drawn as SVG by Recharts: what mui.chart and a
// sheet's charts share. It is given series and rows already made
// (chartData.ts); this picks colours for the theme's mode and draws. Load it
// lazily, since Recharts is large.

import { useTheme } from '@mui/material'
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  LabelList,
  Legend,
  Line,
  LineChart,
  Pie,
  PieChart,
  ReferenceDot,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { otherColor, seriesColors } from './palette.ts'
import { dayTicks, otherKey } from './chartData.ts'

export type PictureKind = 'bar' | 'stackedBar' | 'line' | 'area' | 'pie' | 'funnel'

export interface PictureSeries {
  key: string
  label: string
  other?: boolean // the folded one, drawn grey
}

export interface ChartPictureProps {
  kind: PictureKind
  series: PictureSeries[]
  data: Record<string, string | number | null>[] // a row per x, with s0, s1…
  slices: { x: string; y: number; other?: boolean }[] // of a pie or a funnel
  xLabel(x: string, full?: boolean): string // full: in the tooltip
  days?: boolean // x are days: of many, the axis names the first of each month
  step?: boolean // a line that stays until it changes, as a balance does
  marks?: { x?: unknown; label?: unknown }[] // points of the first series said in words
  fmt(v: number, series?: string): string // series: its key
  axisFmt?(v: number): string // else fmt
  // In a sheet: the axis as wide as what it says, a small legend, and the
  // arrow keys left to the sheet, which has the figures as a table
  small?: boolean
  stacked?: boolean
  legend: boolean
  onSelect?(series: string, x: string): void
  still?: boolean // without moving to where it goes
}

const maxOf = (xs: { v: number }[]) => Math.max(0, ...xs.map((x) => x.v))

export default function ChartPicture({ kind, series, data, slices: given, xLabel, fmt, axisFmt, small, legend, onSelect, still, days, step, marks: wanted, ...p }: ChartPictureProps) {
  const theme = useTheme()
  const mode = theme.palette.mode
  const colors = seriesColors(mode, theme.look?.tokens.chart)
  const grey = otherColor(mode)
  const colorAt = (i: number, other?: boolean) => (other ? grey : colors[i % colors.length])
  const num = (v: unknown) => (typeof v === 'number' ? v : Number(v) || 0)
  const said = (v: unknown, _name?: unknown, item?: { dataKey?: unknown }) => {
    const m = /^s(\d+)$/.exec(String(item?.dataKey ?? ''))
    return fmt(num(v), m ? series[Number(m[1])]?.key : undefined)
  }
  const select = (seriesKey: string, x: string) => {
    if (x !== otherKey && seriesKey !== otherKey) onSelect?.(seriesKey, x)
  }
  const clickable = onSelect ? 'pointer' : undefined
  const axis = { fill: theme.palette.text.secondary, fontSize: 11 } // a stroke would draw them bold
  const legendStyle = small ? { fontSize: 12 } : undefined
  const moves = still ? { isAnimationActive: false } : {}
  const tooltip = (
    <Tooltip
      formatter={said as never}
      labelFormatter={(l) => xLabel(String(l), true)}
      contentStyle={{ background: theme.palette.background.paper, border: `1px solid ${theme.palette.divider}`, borderRadius: 8, color: theme.palette.text.primary, ...(small ? { fontSize: 12, padding: '6px 8px' } : {}) }}
      // Recharts paints its values dark and its hover band light grey
      // whatever the theme: both follow it here
      itemStyle={{ color: theme.palette.text.primary }}
      cursor={{ fill: theme.palette.action.hover, stroke: kind === 'line' || kind === 'area' ? theme.palette.divider : 'none' }}
    />
  )
  const legendText = (v: unknown) => <span style={{ color: theme.palette.text.primary }}>{String(v)}</span>

  let chart
  if (kind === 'pie' || kind === 'funnel') {
    // The value is v, never y or x (a funnel once spread each entry over its
    // trapezoid's geometry, so a y field moved the stage off the chart)
    const slices = given.map((s, i) => ({ id: s.x, v: s.y, name: xLabel(s.x), color: colorAt(i, s.other) }))
    const seriesKey = series.length === 1 ? series[0].key : ''
    const onSlice = (d: unknown) => select(seriesKey, String((d as { payload?: { id?: string } })?.payload?.id ?? ''))
    chart =
      kind === 'pie' ? (
        <PieChart accessibilityLayer={!small}>
          {tooltip}
          {legend && <Legend itemSorter={null} formatter={legendText} iconSize={small ? 10 : undefined} wrapperStyle={legendStyle} />}
          <Pie data={slices} dataKey="v" nameKey="name" innerRadius="45%" outerRadius="80%" startAngle={90} endAngle={-270} paddingAngle={1} stroke={theme.palette.background.paper}
            onClick={onSlice} style={{ cursor: clickable }} {...moves}>
            {slices.map((s) => <Cell key={s.id} fill={s.color} />)}
          </Pie>
        </PieChart>
      ) : (
        // Each stage is its own band, centred, as wide as its value (forge
        // 40h follow-up): a stage with nothing in it is an empty row under
        // its name, never a pinch between its neighbours. A transparent
        // bar before each band centres it (the colour is not a data field
        // named fill, which Recharts would paint that bar with too). Bands
        // are at most 44px tall, so two stages are two bands and not two
        // blocks filling the widget, and they do not grow in: the pad does
        // not animate, so a growing band was drawn off centre and a
        // screenshot could catch it as a sliver.
        <BarChart layout="vertical" data={slices.map((s) => ({ ...s, pad: (maxOf(slices) - s.v) / 2 }))} barCategoryGap={6} maxBarSize={44}>
          <XAxis type="number" hide domain={[0, maxOf(slices) || 1]} />
          <YAxis type="category" dataKey="name" tick={axis} stroke="none" width={88} />
          {tooltip}
          <Bar dataKey="pad" stackId="f" fill="transparent" tooltipType="none" isAnimationActive={false} />
          <Bar dataKey="v" stackId="f" name={series.length === 1 ? series[0].label : undefined} onClick={onSlice} style={{ cursor: clickable }} radius={4} minPointSize={0} isAnimationActive={false}>
            {slices.map((s) => <Cell key={s.id} fill={s.color} />)}
            <LabelList position="center" dataKey="v" fill={theme.palette.text.primary} stroke="none" fontSize={12} formatter={(v: unknown) => fmt(num(v))} style={{ pointerEvents: 'none' }} />
          </Bar>
        </BarChart>
      )
  } else {
    const xs = data.map((row) => String(row.x))
    const stacked = kind === 'stackedBar' || p.stacked === true
    const common = (
      <>
        <CartesianGrid stroke={theme.palette.divider} vertical={false} />
        <XAxis dataKey="x" tickFormatter={(x) => xLabel(String(x))} tick={axis} stroke={theme.palette.divider} ticks={days ? dayTicks(xs) : undefined} />
        <YAxis tickFormatter={(v) => (axisFmt ?? fmt)(num(v))} tick={axis} stroke={theme.palette.divider} width={small ? 'auto' : 64} />
        {tooltip}
        {legend && <Legend itemSorter={null} formatter={legendText} iconSize={small ? 10 : undefined} wrapperStyle={legendStyle} />}
      </>
    )
    const onPoint = (key: string) => (d: { payload?: { x?: string } }) => select(key, String(d?.payload?.x ?? ''))
    // a point each only while they stand apart
    const dot = data.length <= 60 ? { r: 3 } : false
    const curve = step ? 'stepAfter' : 'monotone'
    const low = Math.min(0, ...data.flatMap((row) => series.map((_, i) => num(row[`s${i}`]))))
    // A mark at either end says its words inwards, clear of the axis
    const edge = (at: number) => (at < 0.05 ? 'start' : at > 0.95 ? 'end' : 'middle')
    const extras = (
      <>
        {!small && low < 0 && <ReferenceLine y={0} stroke={theme.palette.text.secondary} />}
        {(wanted ?? []).filter((m) => m && xs.includes(String(m.x))).map((m) => (
          <ReferenceDot key={String(m.x)} x={String(m.x)} y={num(data[xs.indexOf(String(m.x))].s0)} r={6} fill={theme.palette.background.paper} stroke={theme.palette.text.primary} strokeWidth={2} ifOverflow="extendDomain"
            label={{ value: String(m.label ?? ''), position: 'top', textAnchor: edge(xs.indexOf(String(m.x)) / Math.max(1, xs.length - 1)), fill: theme.palette.text.primary, fontSize: 12, stroke: theme.palette.background.default, strokeWidth: 4, paintOrder: 'stroke' }} />
        ))}
      </>
    )
    if (kind === 'line') {
      chart = (
        <LineChart accessibilityLayer={!small} data={data}>
          {common}
          {series.map((s, i) => (
            <Line key={s.key} type={curve} dataKey={`s${i}`} name={s.label} stroke={colorAt(i, s.other)} strokeWidth={2} dot={dot} {...moves}
              activeDot={{ r: 5, onClick: (_e: unknown, d: unknown) => onPoint(s.key)(d as { payload?: { x?: string } }), style: { cursor: clickable } }} />
          ))}
          {extras}
        </LineChart>
      )
    } else if (kind === 'area') {
      chart = (
        <AreaChart accessibilityLayer={!small} data={data}>
          {common}
          {series.map((s, i) => (
            <Area key={s.key} type={curve} dataKey={`s${i}`} name={s.label} stackId={stacked ? 'a' : undefined} stroke={colorAt(i, s.other)} fill={colorAt(i, s.other)} fillOpacity={0.25} {...moves}
              activeDot={{ r: 5, onClick: (_e: unknown, d: unknown) => onPoint(s.key)(d as { payload?: { x?: string } }), style: { cursor: clickable } }} />
          ))}
          {extras}
        </AreaChart>
      )
    } else {
      chart = (
        <BarChart accessibilityLayer={!small} data={data} stackOffset={stacked ? 'sign' : undefined}>
          {common}
          {series.map((s, i) => (
            // At most 120px wide, so one month is a bar and not a wall
            <Bar key={s.key} dataKey={`s${i}`} name={s.label} stackId={stacked ? 'a' : undefined} fill={colorAt(i, s.other)} radius={stacked && i < series.length - 1 ? 0 : [4, 4, 0, 0]} maxBarSize={120} {...moves}
              onClick={onPoint(s.key)} style={{ cursor: clickable }} />
          ))}
        </BarChart>
      )
    }
  }
  return <ResponsiveContainer width="100%" height="100%">{chart}</ResponsiveContainer>
}
