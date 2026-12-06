import { describe, expect, it, vi } from 'vitest'
import {
  certExpiring,
  daysUntil,
  inMaintenance,
  matchesTags,
  nestGroups,
  parseTags,
  tagQuery,
  type ServiceCheck,
} from '@/lib/personal'
import { formatFredValue, sparklinePoints } from '@/components/widgets/renderers/FredWidget'

const now = new Date('2026-12-05T12:00:00Z').getTime()
const check = (change: Partial<ServiceCheck>): ServiceCheck => ({
  service_id: 's',
  check_type: 'http',
  check_target: '',
  interval_seconds: 0,
  accepted_codes: '',
  maintenance_until: null,
  cert_expires_at: null,
  last_checked_at: null,
  ...change,
})

describe('personal: checks', () => {
  it('counts whole days until a date', () => {
    expect(daysUntil('2026-12-06T12:00:00Z', now)).toBe(1)
    expect(daysUntil('2026-12-06T11:59:00Z', now)).toBe(0)
    expect(daysUntil('2026-12-05T11:00:00Z', now)).toBe(-1)
  })

  it('knows a maintenance window that is still open', () => {
    expect(inMaintenance(undefined, now)).toBe(false)
    expect(inMaintenance(check({}), now)).toBe(false)
    expect(inMaintenance(check({ maintenance_until: '2026-12-05T13:00:00Z' }), now)).toBe(true)
    expect(inMaintenance(check({ maintenance_until: '2026-12-05T11:00:00Z' }), now)).toBe(false)
  })

  it('warns about a certificate within 15 days of its end, or past it', () => {
    expect(certExpiring(undefined, now)).toBe(false)
    expect(certExpiring(check({ cert_expires_at: '2026-12-19T12:00:00Z' }), now)).toBe(true)
    expect(certExpiring(check({ cert_expires_at: '2026-12-01T12:00:00Z' }), now)).toBe(true)
    expect(certExpiring(check({ cert_expires_at: '2026-12-21T12:00:00Z' }), now)).toBe(false)
  })
})

describe('personal: tags', () => {
  it('reads tags from one text field', () => {
    expect(parseTags(' #IA, seguridad  osint ')).toEqual(['ia', 'seguridad', 'osint'])
    expect(parseTags('')).toEqual([])
  })

  it('tells a tag query from an ordinary one', () => {
    expect(tagQuery('#ia')).toEqual(['ia'])
    expect(tagQuery(' #IA  #seg ')).toEqual(['ia', 'seg'])
    expect(tagQuery('#')).toEqual([])
    expect(tagQuery('kavita')).toBeNull()
    expect(tagQuery('#ia kavita')).toBeNull()
    expect(tagQuery('')).toBeNull()
  })

  it('matches every tag asked for, the last one as it is being typed', () => {
    const tags = { a: ['ia', 'seguridad'], b: ['ia'] }
    expect(matchesTags({ id: 'a' }, ['ia', 'seg'], tags)).toBe(true)
    expect(matchesTags({ id: 'b' }, ['ia', 'seg'], tags)).toBe(false)
    expect(matchesTags({ id: 'b' }, ['i'], tags)).toBe(true)
    expect(matchesTags({ id: 'a' }, ['seg', 'ia'], tags)).toBe(false) // only the last is a prefix
    expect(matchesTags({ id: 'none' }, ['ia'], tags)).toBe(false)
    // "#" alone lists nothing: no tag starts being typed yet
    expect(matchesTags({ id: 'a' }, [], tags)).toBe(true)
  })
})

describe('personal: groups inside groups', () => {
  const groups = ['infra', 'seguridad', 'osint', 'media', 'urls'].map((id) => ({ id }))

  it('puts every child after its parent, in the order of the groups', () => {
    const nested = nestGroups(groups, { osint: 'seguridad', urls: 'seguridad' })
    expect(nested.map((n) => [n.group.id, n.parentId])).toEqual([
      ['infra', null],
      ['seguridad', null],
      ['osint', 'seguridad'],
      ['urls', 'seguridad'],
      ['media', null],
    ])
  })

  it('keeps a group whose parent is not on this board at the top level', () => {
    const nested = nestGroups(groups, { media: 'gone' })
    expect(nested.map((n) => n.group.id)).toEqual(['infra', 'seguridad', 'osint', 'media', 'urls'])
    expect(nested.every((n) => n.parentId === null)).toBe(true)
  })

  it('loses no group, whatever the parents say', () => {
    // Two groups naming each other: neither is top-level, so nothing would show
    const nested = nestGroups(groups, { infra: 'media', media: 'infra' })
    expect(nested.map((n) => n.group.id).sort()).toEqual(groups.map((g) => g.id).sort())
  })
})

describe('FRED widget', () => {
  it('scales a series into the sparkline box', () => {
    expect(sparklinePoints([])).toBe('')
    expect(sparklinePoints([4.2])).toBe('')
    expect(sparklinePoints([1, 3, 2])).toBe('0.0,26.0 50.0,2.0 100.0,14.0')
    // A flat series is a line, not a division by zero
    expect(sparklinePoints([5, 5])).toBe('0.0,26.0 100.0,26.0')
  })

  it('formats values without trailing zeros', () => {
    expect(formatFredValue(4.21)).toBe('4.21')
    expect(formatFredValue(13.5)).toBe('13.5')
    expect(formatFredValue(1250)).toBe('1250')
    expect(formatFredValue(0.123456)).toBe('0.123')
    expect(formatFredValue(-0.03)).toBe('-0.03')
  })
})

describe('personal: the store follows the board on screen', () => {
  // A fresh copy of the modules for each test: the store keeps its state in them
  async function setup() {
    vi.resetModules()
    const asked: string[] = []
    let tagsOf: Record<string, string[]> = { s: ['uno'] }
    let release: (() => void) | null = null
    const call = vi.fn(async (endpoint: string) => {
      asked.push(endpoint)
      if (release === null && hold) await new Promise<void>((resolve) => (release = resolve))
      return {
        data: endpoint.startsWith('/services/tags')
          ? tagsOf
          : endpoint.includes('parents')
            ? {}
            : [],
      }
    })
    let hold = false
    vi.doMock('@/lib/api', () => ({ api: { call } }))
    const personal = await import('@/lib/personal')
    const store = await import('@/lib/dashboard-store')
    return {
      personal,
      store,
      asked,
      setTags: (next: Record<string, string[]>) => (tagsOf = next),
      holdNext: () => {
        hold = true
        release = null
      },
      letGo: () => {
        hold = false
        release?.()
      },
    }
  }

  it("asks for the user's own extras, then waits before it asks again", async () => {
    const { personal, asked } = await setup()
    await personal.loadPersonalData()
    expect(asked.sort()).toEqual([
      '/groups/layouts',
      '/groups/parents',
      '/services/checks',
      '/services/releases',
      '/services/tags',
    ])
    expect(personal.getPersonalData().tags).toEqual({ s: ['uno'] })
    await personal.loadPersonalData()
    expect(asked).toHaveLength(5)
    await personal.loadPersonalData(true)
    expect(asked).toHaveLength(10)
  })

  it('asks again, for that board, when another board comes on screen', async () => {
    const { personal, store, asked } = await setup()
    await personal.loadPersonalData()
    store.setBoardOnScreen('b-1')
    await personal.loadPersonalData()
    expect(asked.slice(5).sort()).toEqual([
      '/groups/layouts?board=b-1',
      '/groups/parents?board=b-1',
      '/services/checks?board=b-1',
      '/services/releases?board=b-1',
      '/services/tags?board=b-1',
    ])
    // Back on the user's own default board
    store.setBoardOnScreen('')
    await personal.loadPersonalData()
    expect(asked.slice(10).every((endpoint) => !endpoint.includes('?'))).toBe(true)
    expect(asked).toHaveLength(15)
  })

  it('loads once more after a change made while a load was on its way', async () => {
    const { personal, asked, setTags, holdNext, letGo } = await setup()
    holdNext()
    const first = personal.loadPersonalData()
    // Saved while the first load waits for its answer
    setTags({ s: ['uno', 'dos'] })
    const afterSave = personal.loadPersonalData(true)
    const again = personal.loadPersonalData(true)
    letGo()
    await Promise.all([first, afterSave, again])
    expect(personal.getPersonalData().tags).toEqual({ s: ['uno', 'dos'] })
    // The load on its way, and one more for both who asked meanwhile
    expect(asked).toHaveLength(10)
  })

  it('keeps the dashboard going when the requests fail', async () => {
    vi.resetModules()
    vi.doMock('@/lib/api', () => ({ api: {} }))
    const personal = await import('@/lib/personal')
    await expect(personal.loadPersonalData()).resolves.toBeUndefined()
    expect(personal.getPersonalData()).toEqual({
      checks: {},
      tags: {},
      releases: {},
      groupParents: {},
      layouts: {},
    })
  })
})

describe('personal: the layouts of tabs', () => {
  // The server as a map of documents; every request is recorded
  async function setup(stored: Record<string, unknown> = {}) {
    vi.resetModules()
    vi.useFakeTimers()
    const sent: { method: string; endpoint: string; body?: unknown }[] = []
    let failing = false
    const call = vi.fn(async (endpoint: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      if (method !== 'GET') {
        sent.push({
          method,
          endpoint,
          body: init?.body ? JSON.parse(String(init.body)) : undefined,
        })
        if (failing) return { error: { message: 'no' } }
        const id = endpoint.split('/')[2]
        if (method === 'PUT') stored[id] = JSON.parse(String(init?.body))
        else delete stored[id]
        return { data: { group_id: id } }
      }
      if (endpoint.startsWith('/groups/layouts')) return { data: { ...stored } }
      return { data: endpoint.startsWith('/groups') || endpoint.includes('tags') ? {} : [] }
    })
    vi.doMock('@/lib/api', () => ({ api: { call } }))
    const personal = await import('@/lib/personal')
    const { newLayout, setRow } = await import('@/lib/layout')
    return { personal, sent, stored, newLayout, setRow, fail: () => (failing = true) }
  }
  const content = [{ id: 'g-1', tiles: [{ key: 'service:a', w: 2, h: 1 }] }]

  it('reads the layouts the server has and leaves out what is not one', async () => {
    const { personal, newLayout } = await setup()
    const layout = newLayout(content)
    const again = await setup({ 'g-1': layout, 'g-2': { v: 99 }, 'g-3': 'text' })
    await again.personal.loadPersonalData()
    expect(again.personal.getPersonalData().layouts).toEqual({ 'g-1': layout })
    expect(personal.getPersonalData().layouts).toEqual({})
    vi.useRealTimers()
  })

  it('shows a change at once and saves the last one of a burst', async () => {
    const { personal, sent, stored, newLayout, setRow } = await setup()
    const layout = newLayout(content)
    personal.saveLayout('g-1', layout)
    personal.saveLayout('g-1', setRow(layout, 'tall'))
    expect(personal.getPersonalData().layouts['g-1'].row).toBe('tall')
    expect(sent).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(600)
    expect(sent).toHaveLength(1)
    expect(sent[0]).toMatchObject({ method: 'PUT', endpoint: '/groups/g-1/layout' })
    expect((stored['g-1'] as { row: string }).row).toBe('tall')

    // A load that answers while a change waits does not bring the old one back
    personal.saveLayout('g-1', setRow(layout, 'compact'))
    await personal.loadPersonalData(true)
    expect(personal.getPersonalData().layouts['g-1'].row).toBe('compact')
    await personal.flushLayouts()
    expect((stored['g-1'] as { row: string }).row).toBe('compact')

    // Removing it
    personal.saveLayout('g-1', null)
    expect(personal.getPersonalData().layouts).toEqual({})
    await personal.flushLayouts()
    expect(sent[sent.length - 1]).toMatchObject({
      method: 'DELETE',
      endpoint: '/groups/g-1/layout',
    })
    expect(stored).toEqual({})
    vi.useRealTimers()
  })

  it('shows what the server has when a save fails', async () => {
    const { personal, newLayout, setRow, fail } = await setup()
    const layout = newLayout(content)
    personal.saveLayout('g-1', layout)
    await personal.flushLayouts()
    fail()
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    personal.saveLayout('g-1', setRow(layout, 'tall'))
    await personal.flushLayouts()
    expect(error).toHaveBeenCalled()
    expect(personal.getPersonalData().layouts['g-1'].row).toBe('normal')
    error.mockRestore()
    vi.useRealTimers()
  })
})
