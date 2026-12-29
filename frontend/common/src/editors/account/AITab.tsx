// The Account editor's AI tab (forge 250b-2): a person's own of the month (forge 79b-5), the tenant's prepaid AI
// credits, in credits only, buying more of them (forge 250b-4), and keys of one's own.

import { Alert, Box, Button, CircularProgress, LinearProgress, List, ListItem, ListItemText, Stack, Typography } from '@mui/material'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { providerNames, useAICredits, useAICreditShop, type AICreditShop, type AICreditsView } from '../../services/AICredits.ts'
import type { Scope } from '../../services/Config.ts'
import { useSession } from '../../session/session.ts'
import { useChangeable } from '../../settings/access.ts'
import { configuration } from '../../settings/points.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { useContributions } from '../../workbench/extensions/index.ts'
import { SettingsObject } from '../settings/SettingsObject.ts'
import BuyCredits from './BuyCredits.tsx'

const count = (n: number) => n.toLocaleString(undefined, { maximumFractionDigits: 1 })

// The months are UTC's
const dayOf = (at: string) => new Date(at).toLocaleDateString(undefined, { month: 'long', day: 'numeric', timeZone: 'UTC' })

// A person's own AI of the month in a personal tenant (forge 79b-5)
function Mine({ mine, more }: { mine: NonNullable<AICreditsView['mine']>; more: boolean }) {
  const next = dayOf(mine.next)
  return (
    <Stack spacing={1.5}>
      <Box>
        <Typography variant="h4" component="p" sx={{ fontVariantNumeric: 'tabular-nums' }}>{count(mine.left)}</Typography>
        <Typography variant="body2" color="text.secondary">credits left of this month's {count(mine.each)} · {count(mine.each)} new ones on {next}</Typography>
      </Box>
      <LinearProgress variant="determinate" value={Math.min(100, (100 * mine.left) / mine.each)} color={mine.left <= mine.each / 5 ? 'warning' : 'primary'} aria-label="Your credits left this month" sx={{ height: 8, borderRadius: 1 }} />
      {mine.left <= 0 && !more && <Alert severity="warning">You used this month's credits. Until {next}, AI works only with credits that were bought or a key of your own.</Alert>}
      <Typography variant="body2" color="text.secondary">
        They are yours alone, and used before any that were bought. What is left when the month ends does not carry over.
      </Typography>
    </Stack>
  )
}

function Credits({ view, tenant, shop }: { view: AICreditsView; tenant: string; shop?: AICreditShop }) {
  if (view.free) return <Typography variant="body2">{tenant} uses this Axiom's AI without a limit.</Typography>
  // Few are left at a fifth of what was added last, as the notice says it
  const last = view.grants.find((g) => g.credits > 0)?.credits ?? view.given
  const low = view.given > 0 && view.left <= last / 5
  const more = !shop?.offer ? 'Ask whoever runs this Axiom for more credits' : shop.may ? 'Buy more' : `Ask an owner of ${tenant} to buy more`
  return (
    <Stack spacing={1.5}>
      <Box>
        <Typography variant="h4" component="p" sx={{ fontVariantNumeric: 'tabular-nums' }}>{count(view.left)}</Typography>
        <Typography variant="body2" color="text.secondary">credits left of {count(view.given)} · {count(view.month)} used this month</Typography>
      </Box>
      {view.given > 0 && <LinearProgress variant="determinate" value={Math.min(100, (100 * view.left) / view.given)} color={low ? 'warning' : 'primary'} aria-label="Credits left" sx={{ height: 8, borderRadius: 1 }} />}
      {view.left <= 0 && view.mine ? null : view.left <= 0 ? (
        <Alert severity="warning">Without credits, AI works only with a key of your own. {more}, or add a key below.</Alert>
      ) : low ? (
        <Alert severity="info">Few credits are left. When they are used up, AI stops. {more}, or add a key of your own below.</Alert>
      ) : null}
      <Typography variant="body2" color="text.secondary">
        Everyone in {tenant} shares these credits. They pay for chat, agents, search and pictures made with this Axiom's AI keys, and they are never overdrawn.
      </Typography>
      {shop?.offer && shop.may && <BuyCredits offer={shop.offer} />}
      {view.grants.length > 0 && (
        <Box>
          <Typography variant="subtitle2" component="h3">Added</Typography>
          <List dense disablePadding aria-label="Credits added">
            {view.grants.map((g) => (
              <ListItem key={g.id} disableGutters>
                <ListItemText primary={g.credits < 0 ? `${count(-g.credits)} credits taken back` : `+${count(g.credits)} credits`} secondary={<TimeStamp value={g.at} variant="body2" />} />
              </ListItem>
            ))}
          </List>
        </Box>
      )}
    </Stack>
  )
}

export default function AITab({ registry }: { registry: EditorRegistry }) {
  const { account } = useSession()
  const { data, error } = useAICredits()
  const { data: shop } = useAICreditShop()
  const section = useContributions(configuration).find((s) => s.id === 'ai.providers')
  const { schemaOf } = useChangeable()
  const tenant = account?.tenants.find((t) => t.id === account.tenantId)?.name ?? 'Your tenant'
  const may = (scope: Scope) => section && schemaOf(section, scope) !== undefined
  const edit = (scope: Scope) => section && registry.edit(new SettingsObject(section, scope))
  const own = (data?.own ?? []).map((id) => providerNames[id] ?? id)

  return (
    <Stack spacing={4} sx={{ maxWidth: 560 }}>
      {error ? <Alert severity="error">{error.message}</Alert> : !data ? <CircularProgress size={24} /> : data.metered && (
        <Stack spacing={1.5}>
          {data.mine && (
            <>
              <Typography variant="h6" component="h2">Your AI this month</Typography>
              <Mine mine={data.mine} more={data.left > 0} />
            </>
          )}
          {(!data.mine || data.given > 0 || shop?.offer) && (
            <>
              <Typography variant="h6" component="h2" sx={{ pt: data.mine ? 2 : 0 }}>{data.mine ? `Credits bought for ${tenant}` : `AI credits of ${tenant}`}</Typography>
              {data.mine && data.given <= 0
                ? <><Typography variant="body2" color="text.secondary">None yet. Everyone in {tenant} may use them once their own of the month are used up.</Typography>{shop?.offer && shop.may && <BuyCredits offer={shop.offer} />}</>
                : <Credits view={data} tenant={tenant} shop={shop} />}
            </>
          )}
        </Stack>
      )}
      <Stack spacing={1.5}>
        <Typography variant="h6" component="h2">Keys of your own</Typography>
        <Typography variant="body2" color="text.secondary">
          With a key from Google, Anthropic, OpenAI or Azure, or a server of your own, AI is billed to you by them{data?.metered && !data.free ? ' and uses no credits' : ''}.
        </Typography>
        {own.length > 0 && <Typography variant="body2">In use: {own.join(', ')}.</Typography>}
        <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1 }}>
          {may('user') && <Button variant="outlined" onClick={() => edit('user')}>My keys…</Button>}
          {may('tenant') && <Button variant="outlined" onClick={() => edit('tenant')}>Keys for everyone in {tenant}…</Button>}
        </Stack>
      </Stack>
    </Stack>
  )
}
