import assert from 'node:assert/strict'
import { test } from 'node:test'
import { claimBefore, claimFor } from './claim.ts'

const claim = (text: string, n = 1) => claimBefore(text, text.indexOf(`⟦${n}⟧`))

test('the sentence before a citation', () => {
  assert.equal(claim('It is a lease. Notice is **90 days**, in writing ⟦1⟧. More.'), 'Notice is 90 days, in writing')
  assert.equal(claim('It is a lease. Notice is 90 days.⟦1⟧ More.'), 'Notice is 90 days.')
  assert.equal(claim('The rent is $4,250.00 a month ⟦1⟧'), 'The rent is $4,250.00 a month')
})

test('citations beside each other were given for the same', () => {
  assert.equal(claim('Notice is 90 days. ⟦2⟧ ⟦1⟧'), 'Notice is 90 days.')
})

test('a citation inside a sentence parts it', () => {
  const text = 'The term is five years ⟦1⟧ and the rent is due on the first ⟦2⟧.'
  assert.equal(claim(text, 1), 'The term is five years')
  assert.equal(claim(text, 2), 'and the rent is due on the first')
  assert.equal(claim('The rent is due ⟦1⟧ in advance ⟦2⟧.', 2), 'The rent is due in advance')
})

test('a sentence that follows a citation starts anew', () => {
  assert.equal(claim('Rent is due monthly.⟦1⟧ The deposit is two months of it.⟦2⟧', 2), 'The deposit is two months of it.')
})

test('a list item and a paragraph are their own', () => {
  assert.equal(claim('Here is what it says:\n- Term: five years\n- Notice: 90 days ⟦1⟧'), 'Notice: 90 days')
  assert.equal(claim('A heading\n\nThe [deposit](https://x.test/a) is `two` months ⟦1⟧'), 'The deposit is two months')
  assert.equal(claim('⟦1⟧ first'), '')
})

test('a short answer is looked for with its question', () => {
  assert.equal(claimFor('How much **notice** do we give?', 'Ninety days'), 'How much notice do we give? Ninety days')
  const long = 'Either side may end it with ninety days of notice'
  assert.equal(claimFor('How does it end?', long), long)
  assert.equal(claimFor('How does it end?', undefined), undefined)
  assert.equal(claimFor('How does it end?', ''), '')
})
