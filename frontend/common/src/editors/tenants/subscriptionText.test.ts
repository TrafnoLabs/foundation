import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { AppTrial, Paid } from '../../services/AppCatalog.ts'
import { chargeLines, goesLine, limitsLine, paidLine, stoppedLine, trialSoon, trialLine, trialPrice } from './subscriptionText.ts'

const trial: AppTrial = {
  subscription: 'sub_1',
  until: '2027-01-28T18:00:00Z', ends: false, stops: [], total: '17.00', currency: 'usd',
  charges: [{ name: 'Ideas', amount: '12.00', interval: 'month' }, { name: 'Personal', amount: '5.00', interval: 'month' }],
  limits: { members: 3, guests: 20, invites: 20, storageMB: 1024, assignments: 2, jobs: 5 },
}

test('a trial says when it ends and what is charged then', () => {
  assert.equal(trialPrice(trial), '$17.00 a month')
  assert.deepEqual(chargeLines(trial), ['Ideas: $12.00 a month', 'Personal: $5.00 a month'])
  const line = trialLine(trial, 'America/Chicago')
  assert.match(line, /^Free trial until .*28.*\. Then the card is charged \$17\.00 a month\.$/)
  assert.match(trialLine({ ...trial, ends: true }, 'America/Chicago'), /canceled, so nothing is charged/)
  assert.match(trialLine({ ...trial, stops: ['Ideas'] }, 'America/Chicago'), /Ideas is canceled and ends then\.$/)
  // Whoever may not pay it is not told the price
  assert.match(trialLine({ ...trial, charges: [], total: '' }, 'America/Chicago'), /^Free trial until [^.]*\.$/)
  assert.equal(trialPrice({ ...trial, charges: [trial.charges[0], { ...trial.charges[1], interval: 'year' }] }), '$17.00')
})

test('what a trial limits', () => {
  assert.match(limitsLine(trial), /3 people, 20 guests, 20 invitations a day, 1 GB of files/)
  assert.doesNotMatch(limitsLine({ ...trial, limits: { ...trial.limits!, guests: 0, storageMB: 1536 } }), /guests/)
  assert.equal(limitsLine({ ...trial, limits: undefined }), '')
})

test('the main menu counts the days of the last week', () => {
  const at = (days: number) => Date.parse(trial.until) - days * 86_400_000
  assert.equal(trialSoon(trial, at(8)), '')
  assert.equal(trialSoon(trial, at(7)), 'Trial ends in 7 days')
  assert.equal(trialSoon(trial, at(1.5)), 'Trial ends in 2 days')
  assert.equal(trialSoon(trial, at(1.2)), 'Trial ends in 1 day')
  assert.equal(trialSoon(trial, at(0.5)), 'Trial ends within a day')
  assert.equal(trialSoon(trial, at(0)), '')
  assert.equal(trialSoon(undefined, at(1)), '')
})

test('a trial is never called paid, nor one that is over unpaid', () => {
  const p: Paid = { with: 'Ideas', standing: 'paid', until: trial.until, ends: true, trial: true }
  assert.match(paidLine(p, 'America/Chicago'), /^Included in the free trial of Ideas, until /)
  const over: Paid = { ...p, standing: 'stopped' }
  for (const line of [paidLine(over), stoppedLine(over)]) {
    assert.match(line, /free trial of Ideas is over/)
    assert.doesNotMatch(line, /paid/)
  }
  assert.match(stoppedLine({ ...over, trial: false }), /not paid/)
  assert.match(stoppedLine({ ...over, trial: false }, undefined, true), /has ended.*until you subscribe again/)
  assert.equal(goesLine(undefined), '')
  assert.match(goesLine('2027-05-03T12:00:00Z'), /^ This workspace is deleted on .*May 3.*unless you subscribe\.$/)
})
