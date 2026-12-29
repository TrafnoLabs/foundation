import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { SeatPrice } from '../../services/AppCatalog.ts'
import { priceLine, takenLine } from './seatText.ts'

test('how many seats are taken', () => {
  assert.equal(takenLine({ total: 3, taken: 2 }), '2 of 3 seats taken.')
  assert.equal(takenLine({ total: 3, taken: 3 }), 'All 3 seats are taken.')
  assert.equal(takenLine({ total: 1, taken: 1 }), 'The one seat is taken.')
  assert.match(takenLine({ total: 1, taken: 4 }), /^4 members and 1 seat\. Everybody stays/)
  assert.match(takenLine({ total: 0, taken: 4 }), /has ended/)
})

test('what one more seat costs', () => {
  const p: SeatPrice = { limited: true, seats: 3, can: true, rate: '18.00', interval: 'month', currency: 'usd' }
  const day = (at: string) => `<${at}>`
  assert.equal(priceLine(p, day), 'One more seat costs $18.00 a month. The rest of this month is added to your next bill.')
  assert.equal(priceLine({ ...p, discountOff: 50, discountUntil: 'x' }, day), 'One more seat costs $9.00 a month until <x>, then $18.00 a month. The rest of this month is added to your next bill.')
  assert.equal(priceLine({ ...p, discountOff: 25 }, day), 'One more seat costs $13.50 a month with your 25% off. The rest of this month is added to your next bill.')
  assert.match(priceLine({ ...p, trial: true }, day), /once your trial ends\.$/)
  assert.match(priceLine({ ...p, link: true, interval: 'year' }, day), /\$18\.00 a year\. It is a subscription of its own/)
})
