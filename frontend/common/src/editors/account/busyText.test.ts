import assert from 'node:assert/strict'
import { test } from 'node:test'
import { shownBy } from './busyText.ts'

test('a business is said to see the calendars chosen that are still there', () => {
  const calendars = [{ id: 'a', name: 'Family' }, { id: 'b', name: 'Choir' }]
  const seen = (ids: string[]) => shownBy({ id: '1', name: 'Acme', problem: '', calendars: ids }, calendars)
  assert.equal(seen([]), 'It does not see when you are busy here.')
  assert.equal(seen(['gone']), 'It does not see when you are busy here.')
  assert.equal(seen(['b']), 'It sees when you are busy by Choir.')
  assert.equal(seen(['b', 'a', 'gone']), 'It sees when you are busy by Family and Choir.')
})
