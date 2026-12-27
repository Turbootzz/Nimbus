import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { loadBoard, preloadBoard } from '@/lib/board-data'
import { boardKeys } from '@/lib/boards'
import { forgetPages, pageMemory } from '@/lib/page-memory'
import type { Board } from '@/types'

vi.mock('@/lib/api', () => ({
  api: {
    getServices: vi.fn(),
    getGroups: vi.fn(),
    getWidgets: vi.fn(),
    getDashboardData: vi.fn(),
  },
}))

const lab = { id: 'b-lab', owned: true, is_default: false } as Board
const keys = boardKeys('b-lab')
const plex = [{ id: 's1' }]

describe('preloading a board', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getServices).mockResolvedValue({ data: plex } as never)
    vi.mocked(api.getGroups).mockResolvedValue({ data: [] })
    vi.mocked(api.getWidgets).mockResolvedValue({ data: [] })
    vi.mocked(api.getDashboardData).mockResolvedValue({
      data: [{ source_kind: 'widget', source_id: 'w1' }],
    } as never)
  })

  it('has the board ready before it opens', async () => {
    await preloadBoard(lab)
    expect(api.getServices).toHaveBeenCalledWith('b-lab')
    expect(pageMemory().get(keys.services)).toEqual(plex)
    expect(pageMemory().get(keys.snapshots)).toHaveProperty('widget:w1')
  })

  it('asks for a board once, also when it opens before the answer', async () => {
    const running = preloadBoard(lab)
    preloadBoard(lab)
    const [services] = await loadBoard('b-lab')
    await running
    preloadBoard(lab)
    expect(services.data).toEqual(plex)
    expect(api.getServices).toHaveBeenCalledTimes(1)
  })

  it('leaves what the open board got meanwhile', async () => {
    const running = preloadBoard(lab)
    pageMemory().set(keys.services, ['newer'])
    await running
    expect(pageMemory().get(keys.services)).toEqual(['newer'])
  })

  it('does not wait for the live data', async () => {
    let live!: (response: never) => void
    vi.mocked(api.getDashboardData).mockReturnValueOnce(new Promise((resolve) => (live = resolve)))
    const running = preloadBoard(lab)
    await vi.waitFor(() => expect(pageMemory().get(keys.services)).toEqual(plex))
    expect(pageMemory().has(keys.loading)).toBe(false)
    pageMemory().set(keys.snapshots, 'newer')
    live({ data: [] } as never)
    await running
    expect(pageMemory().get(keys.snapshots)).toBe('newer')
  })

  it('remembers no failed load, and lets the board try again', async () => {
    vi.mocked(api.getGroups).mockResolvedValueOnce({ error: { message: 'offline' } })
    await preloadBoard(lab)
    expect(pageMemory().size).toBe(0)
    await loadBoard('b-lab')
    expect(api.getServices).toHaveBeenCalledTimes(2)
  })

  it('leaves nothing behind for the next user', async () => {
    const running = preloadBoard(lab)
    forgetPages()
    await running
    expect(pageMemory().size).toBe(0)
  })
})
