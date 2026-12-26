import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider, useTheme } from '@/contexts/ThemeContext'
import { api } from '@/lib/api'
import { announceDashboardChange } from '@/lib/user-events'
import { getLayoutPendingSnapshot, getLayoutSnapshot } from '@/lib/layout-store'

vi.mock('@/lib/api', () => ({
  api: { getPreferences: vi.fn(), updatePreferences: vi.fn(() => Promise.resolve({ data: {} })) },
}))

// happy-dom's localStorage has no clear()
const store: Record<string, string> = {}
Object.defineProperty(window, 'localStorage', {
  value: {
    getItem: (key: string) => store[key] ?? null,
    setItem: (key: string, value: string) => {
      store[key] = String(value)
    },
    removeItem: (key: string) => {
      delete store[key]
    },
  },
})
Object.defineProperty(window, 'matchMedia', {
  value: () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }),
})

const wrapper = ({ children }: { children: ReactNode }) => <ThemeProvider>{children}</ThemeProvider>

const preferences = (data: object) =>
  vi
    .mocked(api.getPreferences)
    .mockResolvedValue({ data: { theme_mode: 'auto', ...data } } as never)

async function loadTheme() {
  const { result } = renderHook(() => useTheme(), { wrapper })
  await waitFor(() => expect(result.current.loading).toBe(false))
  return result
}

// First: once the wait for the layout has ended it stays ended
describe('ThemeContext layout of a new browser', () => {
  beforeEach(() => {
    Object.keys(store).forEach((key) => delete store[key])
    vi.clearAllMocks()
  })

  it('waits for the preferences, then knows the layout', async () => {
    let answer: (response: never) => void = () => {}
    vi.mocked(api.getPreferences).mockReturnValue(new Promise((resolve) => (answer = resolve)))
    const { result } = renderHook(() => useTheme(), { wrapper })
    await waitFor(() => expect(api.getPreferences).toHaveBeenCalled())
    expect(getLayoutPendingSnapshot()).toBe(true)

    await act(async () => answer({ data: { theme_mode: 'auto', layout_mode: 'canvas' } } as never))
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(getLayoutPendingSnapshot()).toBe(false)
    expect(getLayoutSnapshot()).toBe('canvas')
  })

  it('stops waiting after a while when the preferences do not come', async () => {
    vi.useFakeTimers()
    try {
      let answer: (response: never) => void = () => {}
      vi.mocked(api.getPreferences).mockReturnValue(new Promise((resolve) => (answer = resolve)))
      const { result } = renderHook(() => useTheme(), { wrapper })
      await act(() => vi.advanceTimersByTimeAsync(4900))
      expect(result.current.loading).toBe(true)
      await act(() => vi.advanceTimersByTimeAsync(100))
      expect(result.current.loading).toBe(false)

      // A late answer still applies
      await act(async () =>
        answer({ data: { theme_mode: 'auto', group_display: 'sections' } } as never)
      )
      expect(result.current.groupDisplay).toBe('sections')
    } finally {
      vi.useRealTimers()
    }
  })

  it('stops waiting when the preferences cannot be loaded', async () => {
    vi.mocked(api.getPreferences).mockResolvedValue({ error: { message: 'offline' } })
    await loadTheme()
    expect(store['nimbus-layout']).toBeUndefined()
    expect(getLayoutPendingSnapshot()).toBe(false)
  })
})

describe('ThemeContext group display', () => {
  beforeEach(() => {
    Object.keys(store).forEach((key) => delete store[key])
    vi.clearAllMocks()
  })

  it('has no choice for a new user, so groups follow the layout', async () => {
    store.groupDisplay = 'sections' // stale cache of another account
    preferences({ group_display: null })
    const result = await loadTheme()
    expect(result.current.groupDisplay).toBeNull()
    expect(store.groupDisplay).toBeUndefined()
  })

  it('loads the choice and caches it', async () => {
    preferences({ group_display: 'sections' })
    const result = await loadTheme()
    expect(result.current.groupDisplay).toBe('sections')
    expect(store.groupDisplay).toBe('sections')
  })

  it('keeps a choice made in another tab while the preferences load', async () => {
    let answer: (response: never) => void = () => {}
    vi.mocked(api.getPreferences).mockReturnValue(new Promise((resolve) => (answer = resolve)))
    const { result } = renderHook(() => useTheme(), { wrapper })
    await waitFor(() => expect(api.getPreferences).toHaveBeenCalled())

    store.groupDisplay = 'sections'
    act(() => {
      window.dispatchEvent(
        new StorageEvent('storage', {
          key: 'groupDisplay',
          newValue: 'sections',
          storageArea: localStorage,
        })
      )
    })
    await act(async () => answer({ data: { theme_mode: 'auto', group_display: 'tabs' } } as never))
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.groupDisplay).toBe('sections')
    expect(store.groupDisplay).toBe('sections')
  })

  it('saves a new choice', async () => {
    preferences({ group_display: 'tabs' })
    const result = await loadTheme()
    act(() => result.current.setGroupDisplay('sections'))
    expect(result.current.groupDisplay).toBe('sections')
    expect(store.groupDisplay).toBe('sections')
    expect(api.updatePreferences).toHaveBeenCalledWith({ group_display: 'sections' })
  })
})

describe('ThemeContext when an assistant changes the dashboard', () => {
  it('shows the new settings, also one the user picked before', async () => {
    preferences({ layout_mode: 'classic', theme_accent_color: '#111111' })
    const result = await loadTheme()
    await act(async () => result.current.setLayoutMode('classic'))

    preferences({ layout_mode: 'canvas', theme_accent_color: '#222222' })
    await act(async () => announceDashboardChange())
    await waitFor(() => expect(result.current.accentColor).toBe('#222222'))
    expect(getLayoutSnapshot()).toBe('canvas')
  })

  // A server that answers with what was saved so far, when told to
  const slowServer = async (data: object) => {
    let stored: object = data
    preferences(data)
    const result = await loadTheme()
    const loads: (() => void)[] = []
    const saves: (() => void)[] = []
    vi.mocked(api.getPreferences).mockImplementation(() => {
      const answer = { data: { theme_mode: 'auto', ...stored } } as never
      return new Promise((resolve) => loads.push(() => resolve(answer)))
    })
    vi.mocked(api.updatePreferences).mockImplementation(
      (update) =>
        new Promise((resolve) =>
          saves.push(() => {
            stored = { ...stored, ...update }
            resolve({ data: {} } as never)
          })
        )
    )
    const next = async (queue: (() => void)[]) => {
      await waitFor(() => expect(queue.length).toBeGreaterThan(0))
      await act(async () => queue.shift()!())
    }
    return { result, loads, saves, next }
  }

  it('waits for changes that are not saved yet', async () => {
    const { result, loads, saves, next } = await slowServer({ card_scale: 'medium' })
    act(() => result.current.setCardScale('large'))
    act(() => result.current.setViewMode('list')) // queued behind the first
    act(() => result.current.setGlass({ wallpaperDim: 70 })) // waits for the slider
    await act(async () => announceDashboardChange())
    await next(saves)
    await next(saves)
    expect(loads).toHaveLength(0)
    await next(saves)
    await next(loads)
    expect(result.current.cardScale).toBe('large')
    expect(result.current.viewMode).toBe('list')
    expect(result.current.glass.wallpaperDim).toBe(70)
  })

  it('loads again when the user changes something meanwhile', async () => {
    const { result, loads, saves, next } = await slowServer({ card_scale: 'medium' })
    await act(async () => announceDashboardChange())
    await waitFor(() => expect(loads).toHaveLength(1))
    act(() => result.current.setCardScale('large'))
    await next(loads)
    expect(result.current.cardScale).toBe('large')
    await next(saves)
    await next(loads)
    expect(result.current.cardScale).toBe('large')
    expect(loads).toHaveLength(0)
  })

  it('loads again when another tab changes something meanwhile', async () => {
    const { result, loads, next } = await slowServer({ group_display: 'tabs' })
    await act(async () => announceDashboardChange())
    await waitFor(() => expect(loads).toHaveLength(1))
    act(() => {
      window.dispatchEvent(
        new StorageEvent('storage', {
          key: 'groupDisplay',
          newValue: 'sections',
          storageArea: localStorage,
        })
      )
    })
    await next(loads) // read before the other tab saved
    expect(result.current.groupDisplay).toBe('sections')
    await waitFor(() => expect(loads).toHaveLength(1))
  })

  it('lets the first load finish before it loads the change', async () => {
    const answers: ((response: never) => void)[] = []
    vi.mocked(api.getPreferences).mockImplementation(
      () => new Promise((resolve) => answers.push(resolve as never))
    )
    const { result } = renderHook(() => useTheme(), { wrapper })
    await waitFor(() => expect(answers).toHaveLength(1))
    await act(async () => announceDashboardChange())
    expect(answers).toHaveLength(1)
    await act(async () => answers[0]({ data: { card_scale: 'small' } } as never))
    await waitFor(() => expect(answers).toHaveLength(2))
    await act(async () => answers[1]({ data: { card_scale: 'large' } } as never))
    expect(result.current.cardScale).toBe('large')
  })

  it('loads once more after many changes at once', async () => {
    const { loads, next } = await slowServer({ card_scale: 'medium' })
    await act(async () => announceDashboardChange())
    await waitFor(() => expect(loads).toHaveLength(1))
    await act(async () => {
      for (let i = 0; i < 10; i++) announceDashboardChange()
    })
    expect(loads).toHaveLength(1)
    await next(loads)
    await next(loads)
    expect(loads).toHaveLength(0)
  })

  it('saves a change made right after another save finished', async () => {
    const { result, saves, next } = await slowServer({ card_scale: 'medium' })
    act(() => result.current.setCardScale('large'))
    const { setViewMode } = result.current // of a render while it was saving
    await next(saves)
    act(() => setViewMode('list'))
    await next(saves)
    expect(api.updatePreferences).toHaveBeenLastCalledWith({ view_mode: 'list' })
  })
})
