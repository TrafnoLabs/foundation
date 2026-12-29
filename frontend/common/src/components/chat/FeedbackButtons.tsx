import { IconButton, Stack, Tooltip } from '@mui/material'
import BlockIcon from '@mui/icons-material/Block'
import ThumbDownIcon from '@mui/icons-material/ThumbDown'
import ThumbDownOutlinedIcon from '@mui/icons-material/ThumbDownOutlined'
import type { ChatRound } from './useChatStream.ts'
import type { RoundFeedback } from '../../services/Conversation.ts'
import { pressed } from './verdict.ts'

const choices: { value: 'down' | 'ignore'; label: string; hint: string; on: typeof BlockIcon; off: typeof BlockIcon }[] = [
  {
    value: 'down',
    label: 'Incorrect',
    hint: 'Retrieval or the answer failed: its sources rank lower next time. The round stays in the conversation, so you can correct it.',
    on: ThumbDownIcon,
    off: ThumbDownOutlinedIcon,
  },
  { value: 'ignore', label: 'Ignore', hint: 'Leave this exchange out of the rest of the conversation', on: BlockIcon, off: BlockIcon },
]

// 👎 Incorrect / 🚫 Ignore. With neither chosen a finished reply counts as 👍,
// which has no button (forge 15o); clicking the chosen one returns to that
function FeedbackButtons({ round, onChange }: { round: ChatRound; onChange: (value: RoundFeedback | undefined) => void }) {
  return (
    <Stack direction="row" role="group" aria-label="Feedback on this reply">
      {choices.map((c) => {
        const chosen = round.feedback === c.value
        const Icon = chosen ? c.on : c.off
        return (
          <Tooltip key={c.value} title={`${c.label}: ${c.hint}`}>
            <IconButton
              size="small"
              aria-label={c.label}
              aria-pressed={chosen}
              color={chosen && c.value === 'down' ? 'error' : 'default'}
              onClick={() => onChange(pressed(round, c.value))}
              sx={{ opacity: chosen ? 1 : 0.6 }}
            >
              <Icon sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
        )
      })}
    </Stack>
  )
}

export default FeedbackButtons
