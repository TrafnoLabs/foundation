import assert from 'node:assert/strict'
import { test } from 'node:test'
import { Devices, found, listed, openMicrophone } from './devices.ts'

const headset = { id: 'a1', label: 'Headset' }

test('what was chosen is kept by the browser, and other windows hear of it', () => {
  const kept = new Map<string, string>()
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) }
  const here = new Devices(() => store)
  const there = new Devices(() => store)
  let told = 0
  there.subscribe(() => told++)
  here.choose('microphone', headset)
  there.heard('something else')
  assert.equal(told, 0)
  there.heard([...kept.keys()][0])
  assert.deepEqual([told, there.get().microphone], [1, headset])
  here.choose('microphone', undefined)
  assert.equal(new Devices(() => store).get().microphone, undefined)
  kept.set([...kept.keys()][0], '{"microphone":4,"speaker":{"id":""}}')
  assert.deepEqual(new Devices(() => store).get(), { microphone: undefined, speaker: undefined })
})

test('a browser without storage still lets one choose', () => {
  const d = new Devices(() => {
    throw new Error('refused')
  })
  d.choose('speaker', headset)
  assert.deepEqual(d.get().speaker, headset)
})

test('the list leaves out the browser’s doubles and what it will not name', () => {
  const all = [
    { kind: 'audioinput', deviceId: 'default', label: 'Default - Headset' },
    { kind: 'audioinput', deviceId: 'a1', label: 'Headset' },
    { kind: 'audioinput', deviceId: 'b', label: '' },
    { kind: 'audiooutput', deviceId: 'c', label: 'Speakers' },
  ]
  assert.deepEqual(listed(all, 'microphone'), [headset])
  assert.deepEqual(listed(all, 'speaker'), [{ id: 'c', label: 'Speakers' }])
  assert.deepEqual(found({ id: 'old', label: 'Headset' }, [headset]), headset)
  assert.equal(found({ id: 'old', label: 'Other' }, [headset]), undefined)
})

test('a microphone that is not connected gives the computer’s own; a refusal stays one', async () => {
  const asked: unknown[] = []
  const media = (name: string) => ({
    enumerateDevices: () => Promise.resolve([]),
    getUserMedia: (c: MediaStreamConstraints) => {
      const id = (c.audio as MediaTrackConstraints).deviceId
      asked.push(id)
      return id ? Promise.reject(Object.assign(new Error(name), { name })) : Promise.resolve('own' as unknown as MediaStream)
    },
  })
  assert.equal(await openMicrophone(media('OverconstrainedError'), headset), 'own')
  assert.deepEqual(asked, [{ exact: 'a1' }, undefined])
  await assert.rejects(openMicrophone(media('NotAllowedError'), headset), { name: 'NotAllowedError' })
  await assert.rejects(openMicrophone(undefined, undefined), { name: 'NotAllowedError' })
})

test('a device the browser gave a new id is known by its name', async () => {
  const all = [
    { kind: 'audioinput', deviceId: 'a2', label: 'Headset' },
    { kind: 'audiooutput', deviceId: 's2', label: 'Speakers' },
  ]
  const log: string[] = []
  const mic = (id: string) => ({ id, getTracks: () => [{ stop: () => log.push(`off ${id}`) }] }) as unknown as MediaStream
  const media = {
    enumerateDevices: () => Promise.resolve(all),
    getUserMedia: (c: MediaStreamConstraints) => {
      const id = ((c.audio as MediaTrackConstraints).deviceId as { exact?: string } | undefined)?.exact
      return id === 'a1' ? Promise.reject(Object.assign(new Error('gone'), { name: 'OverconstrainedError' })) : Promise.resolve(mic(id ?? 'own'))
    },
  }
  assert.equal(((await openMicrophone(media, headset)) as unknown as { id: string }).id, 'a2')
  assert.deepEqual(log, ['off own'])
  const d = new Devices(() => ({ getItem: () => JSON.stringify({ microphone: headset, speaker: { id: 's1', label: 'Speakers' } }), setItem: () => {} }))
  d.learn(all)
  assert.deepEqual([d.get().microphone?.id, d.get().speaker?.id], ['a2', 's2'])
})
