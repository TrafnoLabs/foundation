// TimeStamp (forge 26l-1): an instant in the viewer's zone and language,
// the full date, time, zone and offset in its tooltip. The time.stamp
// primitive draws it for server-driven pages; React code uses it directly.

import { Tooltip, Typography, type TypographyProps } from '@mui/material'
import { dayLabel, nearness, quietText, stampText, stampTitle, type StampFormat } from './format.ts'
import { useMinute, useViewerZone } from './zone.ts'

export interface TimeStampProps {
  value: unknown
  format?: StampFormat
  // zone shows the time in another zone than the viewer's
  zone?: string
  variant?: TypographyProps['variant']
  color?: string
  // soonColor is its color in the hour before the instant, and pastColor
  // once it has passed, for a time something is due
  soonColor?: string
  pastColor?: string
  // quietAfter is how many minutes after the instant, when something last
  // moved, it says how long that has been quiet, in quietColor
  quietAfter?: number
  quietColor?: string
  // hover shows the stamp only while its row is hovered or has focus
  reveal?: 'always' | 'hover'
  // more is added to the tooltip on a line of its own
  more?: string
  // prefix and suffix go around the text, as in "edited 4:32 PM"
  prefix?: string
  suffix?: string
  // label is shown in place of the time, which stays in the tooltip, as
  // an "(edited)" mark; alone when there is no time
  label?: string
}

export function TimeStamp({ value, format = 'auto', zone, variant = 'caption', color: plain = 'text.secondary', soonColor, pastColor, quietAfter, quietColor = 'warning.main', reveal = 'always', more, prefix, suffix, label }: TimeStampProps) {
  const viewer = useViewerZone()
  const z = zone || viewer
  const minute = useMinute()
  const now = new Date(minute)
  const text = stampText(value, format, { now, zone: z })
  const quiet = quietText(value, quietAfter, now)
  const color = quiet ? quietColor : { past: pastColor, soon: soonColor, later: undefined }[nearness(value, now)] ?? plain
  if (!text && label) return <Typography component="span" variant={variant} color={color}>{label}</Typography>
  if (!text) return null
  const title = stampTitle(value, { zone: z })
  const hover = reveal === 'hover'
    ? { visibility: 'hidden', '[role="option"]:hover &, [role="option"]:focus-within &, [data-stamp-row]:hover &, [data-stamp-row]:focus-within &': { visibility: 'visible' } }
    : {}
  return (
    <Tooltip title={<span style={{ whiteSpace: 'pre-line' }}>{more ? `${title}\n${more}` : title}</span>} enterDelay={400}>
      <Typography component="time" dateTime={typeof value === 'string' ? value : undefined} variant={variant} color={color} tabIndex={0}
        sx={{ whiteSpace: 'nowrap', cursor: 'default', ...hover }}>
        {label ?? (quiet || <>{prefix}{text}{suffix}</>)}
      </Typography>
    </Tooltip>
  )
}

// DayDivider is the chip a list draws where the viewer's local date changes
export function DayDivider({ value, sticky }: { value: unknown; sticky?: boolean }) {
  const zone = useViewerZone()
  const minute = useMinute()
  const label = dayLabel(value, { now: new Date(minute), zone })
  if (!label) return null
  return (
    <Tooltip title={stampText(value, 'date', { zone })} enterDelay={400}>
      <Typography component="div" role="separator" variant="caption"
        sx={{ display: 'flex', alignItems: 'center', gap: 1, color: 'text.secondary', py: 0.5, '&::before, &::after': sticky ? {} : { content: '""', flex: 1, borderTop: 1, borderColor: 'divider' } }}>
        <Typography component="span" variant="caption" sx={{ px: 1.25, py: 0.25, border: 1, borderColor: 'divider', borderRadius: 4, bgcolor: 'background.paper', fontWeight: 500 }}>
          {label}
        </Typography>
      </Typography>
    </Tooltip>
  )
}
