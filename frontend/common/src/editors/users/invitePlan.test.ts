import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { InviteApp, InvitePreset } from '../../services/Invitations.ts'
import { appLink, broughtBy, changed, choiceOf, choose, movePin, noPlan, pinOffers, planOf } from './invitePlan.ts'

const app = (id: string, name: string, more: Partial<InviteApp> = {}): InviteApp => ({ app: id, name, description: '', kind: 'app', requires: [], offeredAll: false, ...more })
const apps = [app('freelance', 'Freelance marketing', { kind: 'bundle', requires: ['clients', 'mail'] }), app('clients', 'Clients'), app('mail', 'Mail'), app('docs', 'Docs', { offeredAll: true }), app('sales', 'CRM')]
const chat = { link: 'command:open-chat', title: 'Chat' }
const preset: InvitePreset = {
  id: 'marketer', title: 'Marketer', description: '', install: ['freelance'], offer: ['sales'],
  pins: [chat, { link: appLink('mail'), title: 'Mail' }, { link: appLink('sales'), title: 'CRM' }],
}
const links = (pins: { link: string }[]) => pins.map((p) => p.link)

test('a preset fills the plan, and changing the plan leaves the preset alone', () => {
  const plan = planOf(preset)
  const next = choose(plan, apps, 'docs', 'install')
  assert.deepEqual(next.install, ['freelance', 'docs'])
  assert.deepEqual(preset.install, ['freelance'])
  assert.equal(changed(plan, preset), false)
  assert.equal(changed(next, preset), true)
  assert.equal(changed(choose(next, apps, 'docs', 'none'), preset), false)
  assert.deepEqual(planOf(undefined), noPlan)
})

test('an application is installed, offered or not there', () => {
  const plan = planOf(preset)
  assert.deepEqual(apps.map((a) => choiceOf(plan, a)), ['install', 'none', 'none', 'offer', 'offer'])
  const moved = choose(plan, apps, 'sales', 'install')
  assert.deepEqual([moved.install, moved.offer], [['freelance', 'sales'], []])
  assert.equal(broughtBy(plan, apps).get('mail'), 'Freelance marketing')
})

test('a pin goes with the last thing that brings its application', () => {
  const plan = planOf(preset)
  assert.deepEqual(links(choose(plan, apps, 'sales', 'none').pins), ['command:open-chat', appLink('mail')])
  assert.deepEqual(links(choose(plan, apps, 'freelance', 'none').pins), ['command:open-chat', appLink('sales')])
  const both = choose(plan, apps, 'mail', 'install')
  assert.deepEqual(links(choose(both, apps, 'freelance', 'none').pins), links(preset.pins))
})

test('pins to add are the tenant’s applications, then menu entries, without those there', () => {
  const entries = [chat, { link: 'view:spaces', title: 'Spaces' }, { link: appLink('tasks'), title: 'Tasks' }]
  assert.deepEqual(links(pinOffers(planOf(preset), apps, entries)), [appLink('clients'), appLink('docs'), 'view:spaces'])
})

test('pins move within the list', () => {
  const plan = planOf(preset)
  assert.deepEqual(links(movePin(plan, 2, -1).pins), ['command:open-chat', appLink('sales'), appLink('mail')])
  assert.equal(movePin(plan, 0, -1), plan)
  assert.equal(movePin(plan, 2, 1), plan)
})
