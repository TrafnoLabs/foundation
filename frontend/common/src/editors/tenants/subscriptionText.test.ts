import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { AppTrial } from '../../services/AppCatalog.ts'
import { chargeLines, limitsLine, trialLine, trialPrice } from './subscriptionText.ts'

const trial: AppTrial = {
  until: '2027-01-28T18:00:00Z', ends: false, total: '17.00', currency: 'usd',
  charges: [{ name: 'Ideas', amount: '12.00', interval: 'month' }, { name: 'Personal', amount: '5.00', interval: 'month' }],
  limits: { members: 3, guests: 20, invites: 20, storageMB: 1024, assignments: 2, jobs: 5 },
}

test('a trial says when it ends and what is charged then', () => {
  assert.equal(trialPrice(trial), '$17.00 a month')
  assert.deepEqual(chargeLines(trial), ['Ideas: $12.00 a month', 'Personal: $5.00 a month'])
  const line = trialLine(trial, 'America/Chicago')
  assert.match(line, /^Free trial until .*28.*\. Then the card is charged \$17\.00 a month\.$/)
  assert.match(trialLine({ ...trial, ends: true }, 'America/Chicago'), /canceled, so nothing is charged/)
  // Whoever may not pay it is not told the price
  assert.match(trialLine({ ...trial, charges: [], total: '' }, 'America/Chicago'), /^Free trial until [^.]*\.$/)
  assert.equal(trialPrice({ ...trial, charges: [trial.charges[0], { ...trial.charges[1], interval: 'year' }] }), '$17.00')
})

test('what a trial limits', () => {
  assert.match(limitsLine(trial), /3 people, 20 guests, 20 invitations a day, 1 GB of files/)
  assert.doesNotMatch(limitsLine({ ...trial, limits: { ...trial.limits!, guests: 0, storageMB: 1536 } }), /guests/)
  assert.equal(limitsLine({ ...trial, limits: undefined }), '')
})
