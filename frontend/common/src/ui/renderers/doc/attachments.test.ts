import assert from 'node:assert/strict'
import test from 'node:test'
import { bookPassage, filePath, libraryFilesPath, libraryPicturePath, passageQuery, readPath } from '../../../services/messageFilePath.ts'
import { MAX_FILE, isBook, isPicture, pastedName, photoSize, sizeText, take } from './attachments.ts'

test('a drop or paste takes what fits and says why the rest does not', () => {
  const f = (name: string, size = 1) => ({ name, size })
  assert.deepEqual(take([f('a'), f('big', MAX_FILE + 1), f('b')], 0), { files: [f('a'), f('b')], refused: 'big is larger than 25 MB.' })
  const many = take([f('a'), f('b'), f('c')], 8)
  assert.equal(many.files.length, 2)
  assert.equal(many.refused, 'A message takes at most 10 files.')
})

test('a photo is redrawn to at most 2560 px, never larger', () => {
  assert.deepEqual(photoSize(4032, 3024), { width: 2560, height: 1920 })
  assert.deepEqual(photoSize(3024, 4032), { width: 1920, height: 2560 })
  assert.deepEqual(photoSize(800, 600), { width: 800, height: 600 })
})

test('names, kinds and sizes', () => {
  assert.equal(pastedName('image.png', new Date(2026, 11, 22, 9, 5, 7)), 'Screenshot 2026-12-22 09.05.07.png')
  assert.equal(pastedName('shot.png', new Date()), 'shot.png')
  assert.ok(isPicture('image/webp') && !isPicture('image/svg+xml') && !isPicture(undefined))
  assert.deepEqual([sizeText(12), sizeText(2048), sizeText(3 * 1024 * 1024)], ['12 B', '2 KB', '3 MB'])
})

test('the address per client and tenant', () => {
  assert.equal(filePath(false, undefined, 'm1', '9'), '/nexus/files/own/m1/9')
  assert.equal(filePath(false, '2', 'm1', '9'), '/nexus/files/2/m1/9')
  assert.equal(filePath(true, '7', 'a/b', '9'), '/guest/files/7/a%2Fb/9')
  assert.equal(readPath(false, undefined, 'm1', '9'), '/nexus/read/own/m1/9')
  assert.equal(readPath(true, '7', 'a/files/b', '9'), '/guest/read/7/a%2Ffiles%2Fb/9')
  assert.ok(isBook('application/epub+zip') && !isBook('application/zip'))
})

test('a passage of a shared book is found from its source', () => {
  const p = bookPassage('workbench:nexusBook/bk1?page=3&at=412')
  assert.deepEqual(p, { book: 'bk1', page: 3, at: 412 })
  assert.equal(passageQuery(p!, 'the sea & the stair'), '/at?page=3&at=412&q=the%20sea%20%26%20the%20stair')
  for (const other of ['workbench:nexusLibrary/s?volume=1&path=a', 'workbench:nexusBook/bk1?page=3', 'workbench:nexusBook/../x?page=1&at=2', '']) assert.equal(bookPassage(other), undefined)
})

test('a library file finds the pictures beside it, for a guest and a member', () => {
  const at = { space: 'learn', volume: '9001', path: 'crm/mail.md' }
  assert.equal(libraryPicturePath(true, '2', at, '../crm-board.jpg'), '/guest/library/2/learn/9001/crm-board.jpg')
  assert.equal(libraryPicturePath(false, undefined, at, 'a b.png'), '/nexus/library/own/learn/9001/crm/a%20b.png')
  assert.equal(libraryPicturePath(false, undefined, at, '../../out.png'), undefined)
  assert.equal(libraryPicturePath(false, undefined, at, 'mail.md'), undefined)
})

test('a library file is shown from its space, for a guest and a member', () => {
  assert.equal(libraryFilesPath(true, '2', 'learn', '9001'), '/guest/library-files/2/learn/9001')
  assert.equal(libraryFilesPath(false, undefined, 'a/b', '9001'), '/nexus/library-files/own/a%2Fb/9001')
})
