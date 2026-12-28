// mui.chart (forge 40a): bar, stacked bar, line, area, pie and funnel over a
// series prop or aggregate rows (a funnel as centred bands), in the dashboard palette, drawn as SVG by
// Recharts (lazy-loaded with this renderer). The data is chartData.ts (pure,
// tested) and the picture components/charts/ChartPicture.tsx; this formats
// values and sends select {series, x} on a click.

import { useMemo, useState } from 'react'
import { Box, Button, Table, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material'
import type { RendererProps } from '../../../points.ts'
import ChartPicture, { type PictureKind } from '../../../../components/charts/ChartPicture.tsx'
import { dateLabel, foldOther, formatValue, otherKey, seriesFrom, slicesOf, tableOf, xsOf, type Format } from '../../../../components/charts/chartData.ts'

const KINDS: PictureKind[] = ['bar', 'stackedBar', 'line', 'area', 'pie', 'funnel']
const FORMATS: Format[] = ['number', 'money', 'percent', 'duration']

export default function MuiChart(p: RendererProps) {
  const props = p.props
  const kind: PictureKind = KINDS.includes(props.kind as PictureKind) ? (props.kind as PictureKind) : 'bar'
  const format: Format = FORMATS.includes(props.format as Format) ? (props.format as Format) : 'number'
  const currency = typeof props.currency === 'string' && props.currency ? props.currency : 'USD'
  const height = typeof props.height === 'number' && props.height > 0 ? props.height : 240
  const title = typeof props.title === 'string' ? props.title : undefined
  const labels = useMemo(() => (props.labels && typeof props.labels === 'object' ? props.labels : {}) as Record<string, unknown>, [props.labels])

  const { series, xs } = useMemo(() => {
    const s = foldOther(
      seriesFrom({
        series: props.series,
        rows: props.rows,
        xField: props.xField as string | undefined,
        yField: props.yField as string | undefined,
        seriesField: props.seriesField as string | undefined,
        labels,
      }),
    )
    return { series: s, xs: xsOf(s, Array.isArray(props.order) ? props.order : undefined, props.kind === 'funnel') }
  }, [props.series, props.rows, props.xField, props.yField, props.seriesField, props.order, props.kind, labels])

  const dated = props.x === 'day' || props.x === 'month' ? props.x : undefined
  const xLabel = (x: string, full = false) => (x === otherKey ? 'Other' : labels[x] !== undefined && labels[x] !== null ? String(labels[x]) : dated ? dateLabel(x, dated, full) : x)
  const [asTable, setAsTable] = useState(false)
  const round = kind === 'pie' || kind === 'funnel'
  return (
    <Box sx={props.sx as object} role="figure" aria-label={title ?? 'Chart'}>
      {title && <Typography variant="subtitle2" sx={{ mb: 1 }}>{title}</Typography>}
      {xs.length === 0 ? (
        <Box sx={{ height, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
          <Typography variant="body2" color="text.secondary">No data</Typography>
        </Box>
      ) : asTable ? (
        <Box sx={{ maxHeight: Math.max(height, 240), overflow: 'auto' }}>
          <Table size="small" stickyHeader aria-label={title ?? 'Chart'}>
            <TableHead><TableRow><TableCell />{series.map((s) => <TableCell key={s.key} align="right">{s.label}</TableCell>)}</TableRow></TableHead>
            <TableBody>
              {tableOf(series, xs).map((row) => (
                <TableRow key={String(row.x)}>
                  <TableCell component="th" scope="row">{xLabel(String(row.x), true)}</TableCell>
                  {series.map((s, i) => <TableCell key={s.key} align="right">{formatValue(Number(row[`s${i}`]), format === 'money' ? 'amount' : format, currency)}</TableCell>)}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Box>
      ) : (
        <Box sx={{ height, width: '100%' }}>
          <ChartPicture
            kind={kind} series={series} data={round ? [] : tableOf(series, xs)} slices={round ? slicesOf(series, xs, kind) : []} stacked={props.stacked === true}
            xLabel={xLabel} days={dated === 'day'} step={props.step === true} marks={Array.isArray(props.marks) ? (props.marks as { x?: unknown; label?: unknown }[]) : undefined}
            fmt={(v) => formatValue(v, format, currency)}
            legend={typeof props.legend === 'boolean' ? props.legend : series.length > 1}
            onSelect={p.handles('select') ? (s, x) => p.emit('select', { series: s, x }) : undefined}
          />
        </Box>
      )}
      {props.table === true && xs.length > 0 && (
        <Button size="small" onClick={() => setAsTable(!asTable)} sx={{ mt: 0.5 }}>{asTable ? 'Show the chart' : 'Show as a table'}</Button>
      )}
    </Box>
  )
}
