// time.stamp (forge 26l-1): the primitive's renderer, over TimeStamp
import type { RendererProps } from '../../points.ts'
import { TimeStamp } from '../../../time/TimeStamp.tsx'
import type { StampFormat } from '../../../time/format.ts'
import type { TypographyProps } from '@mui/material'

const str = (v: unknown) => (typeof v === 'string' ? v : undefined)

export function TimeStampView(p: RendererProps) {
  return (
    <TimeStamp value={p.props.value} format={(str(p.props.format) as StampFormat) ?? 'auto'} zone={str(p.props.zone)}
      variant={(str(p.props.variant) as TypographyProps['variant']) ?? 'caption'} color={str(p.props.color) ?? 'text.secondary'} soonColor={str(p.props.soonColor)} pastColor={str(p.props.pastColor)}
      quietAfter={typeof p.props.quietAfter === 'number' ? p.props.quietAfter : undefined} quietColor={str(p.props.quietColor)}
      reveal={p.props.reveal === 'hover' ? 'hover' : 'always'} more={str(p.props.more)} prefix={str(p.props.prefix)} suffix={str(p.props.suffix)} label={str(p.props.label)} />
  )
}
