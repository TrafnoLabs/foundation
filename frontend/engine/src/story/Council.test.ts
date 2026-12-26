import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isHawksRest } from './Council.ts'

test('the hearth-watch meets at Hawk\'s Rest (S31)', () => {
  assert.equal(isHawksRest("Hawk's Rest"), true)
  assert.equal(isHawksRest('Sheaflands farmstead kitchen'), false)
})
