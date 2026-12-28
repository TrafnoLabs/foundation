import assert from 'node:assert/strict'
import { test } from 'node:test'
import { codesText, digitsOf, grouped } from './code.ts'

test('a pasted code keeps its six digits', () => {
  assert.equal(digitsOf(' 123 456 '), '123456')
  assert.equal(digitsOf('123-4567'), '123456')
  assert.equal(digitsOf('code'), '')
})

test('a key is grouped to read', () => {
  assert.equal(grouped('ABCDEFGHIJ'), 'ABCD EFGH IJ')
  assert.equal(grouped(''), '')
})

test('the file says whose codes they are', () => {
  assert.match(codesText(['a-b', 'c-d'], 'axiom.example.com', 'dana'), /dana at axiom\.example\.com[\s\S]*a-b\nc-d\n$/)
})
