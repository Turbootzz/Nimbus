import { describe, expect, it } from 'vitest'
import { planSection, planTab } from '@/lib/organizer'

// Three tabs: Infra (with Plataforma), Seguridad (with OSINT and Phishing), Suelto
const groups = [
  { id: 'infra', is_default: true },
  { id: 'plat' },
  { id: 'seg' },
  { id: 'osint' },
  { id: 'phish' },
  { id: 'suelto' },
]
const parents = { plat: 'infra', osint: 'seg', phish: 'seg' }

describe('planSection', () => {
  it('moves a section to another tab, last or before one of its sections', () => {
    expect(planSection(groups, parents, 'osint', 'infra')).toEqual({
      order: ['infra', 'plat', 'osint', 'seg', 'phish', 'suelto'],
      parent: { id: 'osint', parentId: 'infra' },
    })
    expect(planSection(groups, parents, 'osint', 'infra', 'plat')?.order).toEqual([
      'infra',
      'osint',
      'plat',
      'seg',
      'phish',
      'suelto',
    ])
  })

  it('reorders inside a tab without a new parent', () => {
    expect(planSection(groups, parents, 'phish', 'seg', 'osint')).toEqual({
      order: ['infra', 'plat', 'seg', 'phish', 'osint', 'suelto'],
    })
    // Already there
    expect(planSection(groups, parents, 'osint', 'seg', 'phish')).toBeNull()
    expect(planSection(groups, parents, 'phish', 'seg')).toBeNull()
  })

  it('puts a tab without sections inside another tab', () => {
    expect(planSection(groups, parents, 'suelto', 'seg', 'osint')).toEqual({
      order: ['infra', 'plat', 'seg', 'suelto', 'osint', 'phish'],
      parent: { id: 'suelto', parentId: 'seg' },
    })
  })

  it('refuses what groups can not do', () => {
    // One level deep: a tab with sections stays a tab, and a section holds none
    expect(planSection(groups, parents, 'seg', 'infra')).toBeNull()
    expect(planSection(groups, parents, 'suelto', 'osint')).toBeNull()
    // The default group is always a tab
    expect(planSection(groups, parents, 'infra', 'seg')).toBeNull()
    expect(planSection(groups, parents, 'osint', 'osint')).toBeNull()
    expect(planSection(groups, parents, 'nobody', 'seg')).toBeNull()
    expect(planSection(groups, parents, 'osint', 'nowhere')).toBeNull()
  })
})

describe('planTab', () => {
  it('moves a tab with its sections', () => {
    expect(planTab(groups, parents, 'seg', 'infra')).toEqual({
      order: ['seg', 'osint', 'phish', 'infra', 'plat', 'suelto'],
    })
    expect(planTab(groups, parents, 'infra')).toEqual({
      order: ['seg', 'osint', 'phish', 'suelto', 'infra', 'plat'],
    })
    expect(planTab(groups, parents, 'suelto')).toBeNull()
    expect(planTab(groups, parents, 'seg', 'seg')).toBeNull()
  })

  it('makes a section a tab of its own', () => {
    expect(planTab(groups, parents, 'osint')).toEqual({
      order: ['infra', 'plat', 'seg', 'phish', 'suelto', 'osint'],
      parent: { id: 'osint', parentId: '' },
    })
    expect(planTab(groups, parents, 'plat', 'seg')).toEqual({
      order: ['infra', 'plat', 'seg', 'osint', 'phish', 'suelto'],
      parent: { id: 'plat', parentId: '' },
    })
    expect(planTab(groups, parents, 'nobody')).toBeNull()
  })

  it('reads groups whose stored order has the sections apart from their tab', () => {
    const mixed = [{ id: 'osint' }, { id: 'seg' }, { id: 'infra' }, { id: 'phish' }]
    expect(planTab(mixed, { osint: 'seg', phish: 'seg' }, 'infra', 'seg')).toEqual({
      order: ['infra', 'seg', 'osint', 'phish'],
    })
  })
})
