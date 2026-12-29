import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { AppTrial, BundleChange, Paid, Subscribed } from '../../services/AppCatalog.ts'
import { changeLines, chargeLines, goesLine, hasLine, limitsLine, paidLine, stoppedLine, trialSoon, trialLine, trialPrice } from './subscriptionText.ts'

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

test('what a workspace has, and what it changes to', () => {
  const x: Subscribed = { subscription: 's', name: 'Shop', item: 'i', app: 'shop', bundle: true, amount: '39.00', interval: 'month', quantity: 1, until: '2027-01-26T18:00:00Z', ends: false, trial: false, unpaid: false, change: true, end: true }
  const zone = 'America/Chicago'
  assert.match(hasLine(x, 'usd', zone), /^Shop, \$39\.00 a month\. Charged next on .*Jan 26/)
  assert.match(hasLine({ ...x, next: { name: 'Ideas', amount: '12.00', interval: 'month' } }, 'usd', zone), /From .*Jan 26.*: Ideas, \$12\.00 a month\.$/)
  assert.match(hasLine({ ...x, ends: true }, 'usd', zone), /Canceled: it ends .*Jan 26.*nothing more is charged/)
  assert.match(hasLine({ ...x, unpaid: true, quantity: 3 }, 'usd', zone), /^Shop × 3, .*did not go through/)
})

test('what a change does is said before it', () => {
  const c: BundleChange = { name: 'Shop', now: true, trial: false, today: '15.23', currency: 'usd', then: { name: 'Shop', amount: '39.00', interval: 'month' }, at: '2027-01-26T18:00:00Z', loses: ['Ideas'], gains: ['Store', 'Billing'], discount: 'Holidays', card: { brand: 'visa', last4: '4242' }, prorate: '' }
  const [first, ...rest] = changeLines(c, 'America/Chicago')
  assert.match(first, /ending in 4242 is charged \$15\.23 today.*From .*Jan 26.* on it costs \$39\.00 a month\.$/)
  assert.equal(rest.length, 3)
  assert.match(rest[1], /Ideas can be read and exported from now on/)
  assert.match(changeLines({ ...c, today: '0.00' })[0], /covers it, so nothing is charged today/)
  assert.match(changeLines({ ...c, trial: true, today: '0.00' })[0], /nothing is charged in the free trial/)
  const later = changeLines({ ...c, now: false, today: '0.00', gains: [], discount: '' })
  assert.match(later[0], /^Nothing is charged today\. Everything stays as it is until/)
  assert.match(later[1], /from then on/)
})
