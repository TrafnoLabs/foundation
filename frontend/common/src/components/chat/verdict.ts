import type { Round, RoundFeedback } from '../../services/Conversation.ts'

// What a round's verdict is once its person marks it neither 👎 nor 🚫
// (forge 15o): a finished reply counts as 👍, as the server gave it when it
// ended; a stopped one has no verdict
export function unmarked(round: Pick<Round, 'status' | 'reply'>): RoundFeedback | undefined {
  return round.status === 200 && round.reply ? 'up' : undefined
}

// The verdict after a press of 👎 or 🚫: pressing the chosen one takes it back
export function pressed(round: Pick<Round, 'status' | 'reply' | 'feedback'>, choice: 'down' | 'ignore'): RoundFeedback | undefined {
  return round.feedback === choice ? unmarked(round) : choice
}
