import { renderHook, act, waitFor } from '@testing-library/react'
import { ThemeProvider, useTheme } from '@/contexts/ThemeContext'
import { ReactNode } from 'react'
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { api } from '@/lib/api'
import { measureWallpaper } from '@/lib/wallpaper'

// No picture loads in happy-dom: a wallpaper stays unmeasured unless a test
// gives its luminance sample
const unmeasured = () => new Promise<number[] | null>(() => {})
vi.mock('@/lib/wallpaper', async (original) => ({
  ...(await original<typeof import('@/lib/wallpaper')>()),
  measureWallpaper: vi.fn(),
}))

// Mock the API module
vi.mock('@/lib/api', () => ({
  api: {
    getPreferences: vi.fn(() =>
      Promise.resolve({
        data: {
          theme_mode: 'auto',
          theme_background: null,
          theme_accent_color: null,
          open_in_new_tab: true,
        },
      })
    ),
    updatePreferences: vi.fn(() => Promise.resolve({ data: {} })),
    uploadWallpaper: vi.fn(),
  },
}))

// Mock localStorage
const localStorageMock = (() => {
  let store: Record<string, string> = {}

  return {
    getItem: (key: string) => store[key] || null,
    setItem: (key: string, value: string) => {
      store[key] = value.toString()
    },
    removeItem: (key: string) => {
      delete store[key]
    },
    clear: () => {
      store = {}
    },
  }
})()

Object.defineProperty(window, 'localStorage', {
  value: localStorageMock,
})

// Store event listeners for testing
let matchMediaListeners: ((e: MediaQueryListEvent) => void)[] = []

// Mock matchMedia
const mockMatchMedia = (matches: boolean) => {
  matchMediaListeners = []
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation((query) => ({
      matches,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn((event: string, listener: (e: MediaQueryListEvent) => void) => {
        if (event === 'change') {
          matchMediaListeners.push(listener)
        }
      }),
      removeEventListener: vi.fn((event: string, listener: (e: MediaQueryListEvent) => void) => {
        if (event === 'change') {
          matchMediaListeners = matchMediaListeners.filter((l) => l !== listener)
        }
      }),
      dispatchEvent: vi.fn(),
    })),
  })
}

describe('ThemeContext', () => {
  beforeEach(() => {
    localStorageMock.clear()
    vi.clearAllMocks()
    vi.mocked(measureWallpaper).mockImplementation(unmeasured)
    mockMatchMedia(false) // Default to light system theme
  })

  const wrapper = ({ children }: { children: ReactNode }) => (
    <ThemeProvider>{children}</ThemeProvider>
  )

  describe('Initial state and system theme detection', () => {
    it('should initialize with auto theme mode', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      expect(result.current.theme).toBe('auto')
    })

    it('should detect system light theme when in auto mode', async () => {
      mockMatchMedia(false) // System is light
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      expect(result.current.theme).toBe('auto')
      expect(result.current.effectiveTheme).toBe('light')
    })

    it('should detect system dark theme when in auto mode', async () => {
      mockMatchMedia(true) // System is dark
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      expect(result.current.theme).toBe('auto')
      expect(result.current.effectiveTheme).toBe('dark')
    })
  })

  describe('Manual theme switching', () => {
    it('should switch to light theme manually', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('light')
      })

      expect(result.current.theme).toBe('light')
      expect(result.current.effectiveTheme).toBe('light')
      expect(localStorage.getItem('theme')).toBe('light')
    })

    it('should switch to dark theme manually', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('dark')
      })

      expect(result.current.theme).toBe('dark')
      expect(result.current.effectiveTheme).toBe('dark')
      expect(localStorage.getItem('theme')).toBe('dark')
    })

    it('should switch back to auto mode', async () => {
      mockMatchMedia(false) // System is light
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      // First set to manual dark
      act(() => {
        result.current.setTheme('dark')
      })

      expect(result.current.theme).toBe('dark')
      expect(result.current.effectiveTheme).toBe('dark')

      // Then switch back to auto
      act(() => {
        result.current.setTheme('auto')
      })

      expect(result.current.theme).toBe('auto')
      expect(result.current.effectiveTheme).toBe('light') // System is light
      expect(localStorage.getItem('theme')).toBe('auto')
    })
  })

  describe('effectiveTheme resolution', () => {
    it('should resolve effectiveTheme correctly in auto mode with light system', async () => {
      mockMatchMedia(false) // System is light
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('auto')
      })

      expect(result.current.effectiveTheme).toBe('light')
    })

    it('should resolve effectiveTheme correctly in auto mode with dark system', async () => {
      mockMatchMedia(true) // System is dark
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('auto')
      })

      expect(result.current.effectiveTheme).toBe('dark')
    })

    it('should resolve effectiveTheme to light in manual light mode regardless of system', async () => {
      mockMatchMedia(true) // System is dark
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('light')
      })

      expect(result.current.effectiveTheme).toBe('light')
    })

    it('should resolve effectiveTheme to dark in manual dark mode regardless of system', async () => {
      mockMatchMedia(false) // System is light
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('dark')
      })

      expect(result.current.effectiveTheme).toBe('dark')
    })
  })

  describe('DOM class application', () => {
    it('should apply .dark class when theme is dark', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('dark')
      })

      await waitFor(() => {
        expect(document.documentElement.classList.contains('dark')).toBe(true)
        expect(document.documentElement.classList.contains('light')).toBe(false)
        expect(document.documentElement.classList.contains('auto')).toBe(false)
      })
    })

    it('should apply .light class when theme is light', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('light')
      })

      await waitFor(() => {
        expect(document.documentElement.classList.contains('light')).toBe(true)
        expect(document.documentElement.classList.contains('dark')).toBe(false)
        expect(document.documentElement.classList.contains('auto')).toBe(false)
      })
    })

    it('should apply .auto class when theme is auto', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('auto')
      })

      await waitFor(() => {
        expect(document.documentElement.classList.contains('auto')).toBe(true)
        expect(document.documentElement.classList.contains('dark')).toBe(false)
        expect(document.documentElement.classList.contains('light')).toBe(false)
      })
    })
  })

  describe('LocalStorage persistence', () => {
    it('should save theme preference to localStorage', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setTheme('dark')
      })

      expect(localStorage.getItem('theme')).toBe('dark')
    })

    it('should load theme from localStorage on mount', async () => {
      localStorage.setItem('theme', 'dark')

      const { result } = renderHook(() => useTheme(), { wrapper })

      // Should load from localStorage immediately
      expect(result.current.theme).toBe('dark')
    })
  })

  describe('Accent color', () => {
    it('should set and persist accent color', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setAccentColor('#FF5733')
      })

      expect(result.current.accentColor).toBe('#FF5733')
      expect(localStorage.getItem('accentColor')).toBe('#FF5733')
    })

    it('should clear accent color when set to undefined', async () => {
      localStorage.setItem('accentColor', '#FF5733')
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setAccentColor(undefined)
      })

      expect(result.current.accentColor).toBeUndefined()
      expect(localStorage.getItem('accentColor')).toBeNull()
    })
  })

  describe('Background image', () => {
    it('should set and persist background', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      const bgUrl = 'https://example.com/bg.jpg'
      act(() => {
        result.current.setBackground(bgUrl)
      })

      expect(result.current.background).toBe(bgUrl)
      expect(localStorage.getItem('background')).toBe(bgUrl)
    })

    it('should clear background when set to undefined', async () => {
      localStorage.setItem('background', 'https://example.com/bg.jpg')
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      act(() => {
        result.current.setBackground(undefined)
      })

      expect(result.current.background).toBeUndefined()
      expect(localStorage.getItem('background')).toBeNull()
    })
  })

  describe('Wallpaper and glass cards', () => {
    const cssVar = (name: string) => document.documentElement.style.getPropertyValue(name)

    it('applies, caches and saves the glass settings', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))

      act(() => {
        result.current.setBackground('https://example.com/bg.jpg')
      })
      act(() => {
        result.current.setGlass({ wallpaperBlur: 6, cardBlur: 12 })
      })

      expect(result.current.glass).toEqual({
        wallpaperBlur: 6,
        wallpaperDim: 0,
        cardOpacity: 100,
        cardBlur: 12,
      })
      expect(cssVar('--wallpaper-image')).toBe('url("https://example.com/bg.jpg")')
      expect(cssVar('--wallpaper-blur')).toBe('6px')
      expect(cssVar('--card-backdrop')).toBe('blur(12px)')
      expect(JSON.parse(localStorage.getItem('glassVars')!)['--card-opacity']).toBe('100%')
      expect(JSON.parse(localStorage.getItem('glass')!).cardBlur).toBe(12)
      const { api } = await import('@/lib/api')
      await waitFor(() =>
        expect(api.updatePreferences).toHaveBeenCalledWith(
          expect.objectContaining({ wallpaper_blur: 6, wallpaper_dim: 0, card_opacity: 100 })
        )
      )
    })

    it('marks the page while a wallpaper is shown', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))
      const root = document.documentElement
      expect(root.hasAttribute('data-wallpaper')).toBe(false)

      act(() => {
        result.current.setBackground('https://example.com/bg.jpg')
      })
      expect(root.hasAttribute('data-wallpaper')).toBe(true)

      // A value that is not an http(s) URL shows no wallpaper
      act(() => {
        result.current.setBackground('javascript:alert(1)')
      })
      expect(root.hasAttribute('data-wallpaper')).toBe(false)
    })

    it('lets text and see-through cards follow the tone of the wallpaper', async () => {
      const dark = Array<number>(16).fill(0.05)
      vi.mocked(measureWallpaper).mockResolvedValue(dark)
      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))
      const root = document.documentElement

      act(() => {
        result.current.setTheme('light')
        result.current.setBackground('https://example.com/bg.jpg')
      })
      await waitFor(() => expect(root.getAttribute('data-wallpaper-tone')).toBe('dark'))
      expect(root.hasAttribute('data-wallpaper-even')).toBe(true)
      // Cards keep the theme's colours until they are see-through. A solid
      // card shows nothing of the wallpaper; from 60% they clash with it.
      expect(root.hasAttribute('data-tone-cards')).toBe(false)
      expect(root.hasAttribute('data-tone-clash')).toBe(false)
      act(() => {
        result.current.setGlass({ cardOpacity: 80 })
      })
      expect(root.hasAttribute('data-tone-cards')).toBe(false)
      expect(root.hasAttribute('data-tone-clash')).toBe(true)
      expect(JSON.parse(localStorage.getItem('glassVars')!)).toMatchObject({ clash: true })

      act(() => {
        result.current.setGlass({ cardOpacity: 40 })
      })
      expect(root.hasAttribute('data-tone-cards')).toBe(true)
      expect(root.hasAttribute('data-tone-clash')).toBe(false)
      expect(JSON.parse(localStorage.getItem('glassVars')!)).toMatchObject({
        tone: 'dark',
        even: true,
        toneCards: true,
        clash: false,
      })

      // The theme has the wallpaper's tone already
      act(() => {
        result.current.setTheme('dark')
      })
      expect(root.getAttribute('data-wallpaper-tone')).toBe('dark')
      expect(root.hasAttribute('data-tone-cards')).toBe(false)
      expect(root.hasAttribute('data-tone-clash')).toBe(false)

      // A picture with a bright part: text keeps its surface, cards still follow
      vi.mocked(measureWallpaper).mockResolvedValue([...dark, 0.9, 0.9])
      act(() => {
        result.current.setTheme('light')
        result.current.setBackground('https://example.com/mixed.jpg')
      })
      // The cards only follow again once the new picture is measured
      await waitFor(() => expect(root.hasAttribute('data-tone-cards')).toBe(true))
      expect(root.getAttribute('data-wallpaper-tone')).toBe('dark')
      expect(root.hasAttribute('data-wallpaper-even')).toBe(false)

      // A preset has no colours for the other tone
      act(() => {
        result.current.setPreset('gruvbox-light')
      })
      expect(root.hasAttribute('data-wallpaper-tone')).toBe(false)
      expect(root.hasAttribute('data-tone-cards')).toBe(false)
      act(() => {
        result.current.setPreset('default')
      })
      expect(root.hasAttribute('data-tone-cards')).toBe(true)

      // A new wallpaper has no tone while it is being measured, and none
      // when the browser cannot read it
      let finish!: (sample: number[] | null) => void
      vi.mocked(measureWallpaper).mockReturnValue(new Promise((resolve) => (finish = resolve)))
      act(() => {
        result.current.setBackground('https://example.com/other.jpg')
      })
      expect(root.hasAttribute('data-wallpaper-tone')).toBe(false)
      expect(root.hasAttribute('data-tone-cards')).toBe(false)
      expect(JSON.parse(localStorage.getItem('glassVars')!)).toMatchObject({
        tone: null,
        toneCards: false,
      })
      await act(async () => finish(null))
      expect(root.hasAttribute('data-wallpaper-tone')).toBe(false)
    })

    it('keeps the tone ThemeScript painted until the wallpaper is measured', async () => {
      // As after a reload: the attributes come from the cache, the picture
      // is not measured yet
      localStorage.setItem('background', 'https://example.com/bg.jpg')
      vi.mocked(api.getPreferences).mockResolvedValueOnce({
        data: { theme_mode: 'light', theme_background: 'https://example.com/bg.jpg' },
      } as Awaited<ReturnType<typeof api.getPreferences>>)
      const root = document.documentElement
      root.style.setProperty('--wallpaper-image', 'url("https://example.com/bg.jpg")')
      root.setAttribute('data-wallpaper-tone', 'dark')
      root.setAttribute('data-wallpaper-even', '')

      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))
      expect(root.getAttribute('data-wallpaper-tone')).toBe('dark')
      expect(root.hasAttribute('data-wallpaper-even')).toBe(true)

      // The cards go by that tone with the settings of now
      expect(root.hasAttribute('data-tone-cards')).toBe(false)
      act(() => {
        result.current.setGlass({ cardOpacity: 40 })
      })
      expect(root.hasAttribute('data-tone-cards')).toBe(true)

      act(() => {
        result.current.setBackground(undefined)
      })
      expect(root.hasAttribute('data-wallpaper-tone')).toBe(false)
      expect(root.hasAttribute('data-wallpaper-even')).toBe(false)
    })

    it('drops a painted tone that is for another wallpaper or for the default theme', async () => {
      const cached = { theme_mode: 'light', theme_background: 'https://example.com/bg.jpg' }
      const root = document.documentElement
      const reload = async (preferences: object) => {
        localStorage.setItem('background', cached.theme_background)
        vi.mocked(api.getPreferences).mockResolvedValueOnce({
          data: preferences,
        } as Awaited<ReturnType<typeof api.getPreferences>>)
        root.style.setProperty('--wallpaper-image', 'url("https://example.com/bg.jpg")')
        root.setAttribute('data-wallpaper-tone', 'dark')
        root.setAttribute('data-wallpaper-even', '')
        const { result, unmount } = renderHook(() => useTheme(), { wrapper })
        await waitFor(() => expect(result.current.loading).toBe(false))
        return { result, unmount }
      }

      // Another wallpaper was picked elsewhere since the cache was written
      const other = await reload({ ...cached, theme_background: 'https://example.com/day.jpg' })
      expect(root.hasAttribute('data-wallpaper-tone')).toBe(false)
      expect(root.hasAttribute('data-wallpaper-even')).toBe(false)
      other.unmount()

      // A preset picked before the wallpaper is measured
      const { result } = await reload(cached)
      expect(root.getAttribute('data-wallpaper-tone')).toBe('dark')
      act(() => {
        result.current.setPreset('gruvbox-light')
      })
      expect(root.hasAttribute('data-wallpaper-tone')).toBe(false)
      expect(root.hasAttribute('data-wallpaper-even')).toBe(false)
    })

    it('does not drop the cached card tone on a reload', async () => {
      const cached = { theme_mode: 'light', theme_background: 'https://example.com/bg.jpg' }
      localStorage.setItem('theme', cached.theme_mode)
      localStorage.setItem('background', cached.theme_background)
      localStorage.setItem('glass', JSON.stringify({ cardOpacity: 45 }))
      vi.mocked(api.getPreferences).mockResolvedValueOnce({
        data: { ...cached, card_opacity: 45 },
      } as Awaited<ReturnType<typeof api.getPreferences>>)
      const root = document.documentElement
      root.style.setProperty('--wallpaper-image', 'url("https://example.com/bg.jpg")')
      root.setAttribute('data-wallpaper-tone', 'dark')
      root.setAttribute('data-tone-cards', '')
      const toggle = vi.spyOn(root, 'toggleAttribute')

      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))
      expect(toggle).not.toHaveBeenCalledWith('data-tone-cards', false)
      expect(root.hasAttribute('data-tone-cards')).toBe(true)
    })

    it('keeps see-through cards readable by raising the dim', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))

      act(() => {
        result.current.setGlass({ cardOpacity: 40 })
      })
      expect(result.current.glass.wallpaperDim).toBe(30)
      expect(cssVar('--card-opacity')).toBe('40%')
      // Without a wallpaper there is nothing to dim
      expect(cssVar('--wallpaper-dim')).toBe('0')
    })

    it('loads an uploaded wallpaper from the API server', async () => {
      const { api } = await import('@/lib/api')
      vi.mocked(api.uploadWallpaper).mockResolvedValue({
        data: { theme_background: '/uploads/wallpapers/abc.jpg' } as never,
      })
      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))

      let error: string | null = 'unset'
      await act(async () => {
        error = await result.current.uploadWallpaper(new File(['x'], 'bg.jpg'))
      })
      expect(error).toBeNull()
      expect(result.current.background).toBe('/uploads/wallpapers/abc.jpg')
      expect(cssVar('--wallpaper-image')).toMatch(
        /^url\("http:\/\/localhost:8080\/api\/v1\/uploads\/wallpapers\/abc\.jpg"\)$/
      )

      // An upload waits for a save that is still on its way
      let finishSave: () => void = () => {}
      vi.mocked(api.updatePreferences).mockImplementationOnce(
        () => new Promise((resolve) => (finishSave = () => resolve({ data: {} as never })))
      )
      vi.mocked(api.uploadWallpaper).mockClear()
      act(() => {
        result.current.setBackground('https://example.com/old.jpg')
      })
      let upload: Promise<string | null> = Promise.resolve(null)
      act(() => {
        upload = result.current.uploadWallpaper(new File(['x'], 'bg.jpg'))
      })
      await Promise.resolve()
      expect(api.uploadWallpaper).not.toHaveBeenCalled()
      await act(async () => {
        finishSave()
        await upload
      })
      expect(api.uploadWallpaper).toHaveBeenCalledTimes(1)

      vi.mocked(api.uploadWallpaper).mockResolvedValue({ error: { message: 'Too big' } })
      await act(async () => {
        error = await result.current.uploadWallpaper(new File(['x'], 'bg.jpg'))
      })
      expect(error).toBe('Too big')
    })

    it('ignores a non-http background', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))
      act(() => {
        result.current.setBackground('javascript:alert(1)')
      })
      expect(cssVar('--wallpaper-image')).toBe('none')
    })
  })

  describe('Status strip', () => {
    it('drops cached chips that are not chips', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })
      await waitFor(() => expect(result.current.loading).toBe(false))
      const chip = { source: 'widget', id: 'w-1', kpi: 'CPU' }
      act(() => {
        window.dispatchEvent(
          new StorageEvent('storage', {
            key: 'statusStrip',
            newValue: JSON.stringify({ enabled: true, chips: [null, { source: 'x' }, chip] }),
            storageArea: localStorage,
          })
        )
      })
      expect(result.current.statusStrip).toEqual({ enabled: true, chips: [chip] })
    })
  })

  describe('Open in new tab preference', () => {
    it('should toggle openInNewTab setting', async () => {
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      // Default is true
      expect(result.current.openInNewTab).toBe(true)

      act(() => {
        result.current.setOpenInNewTab(false)
      })

      expect(result.current.openInNewTab).toBe(false)
      expect(localStorage.getItem('openInNewTab')).toBe('false')

      act(() => {
        result.current.setOpenInNewTab(true)
      })

      expect(result.current.openInNewTab).toBe(true)
      expect(localStorage.getItem('openInNewTab')).toBe('true')
    })
  })

  describe('Runtime system theme changes', () => {
    it('should update effectiveTheme when system theme changes in auto mode', async () => {
      // Start with light system theme
      mockMatchMedia(false)
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      // Ensure we're in auto mode
      act(() => {
        result.current.setTheme('auto')
      })

      expect(result.current.theme).toBe('auto')
      expect(result.current.effectiveTheme).toBe('light')

      // Simulate system theme change to dark by calling the registered listeners
      act(() => {
        const event = { matches: true } as MediaQueryListEvent
        matchMediaListeners.forEach((listener) => listener(event))
      })

      await waitFor(() => {
        expect(result.current.effectiveTheme).toBe('dark')
      })

      // Theme mode should still be auto
      expect(result.current.theme).toBe('auto')
    })

    it('should not affect manual theme when system theme changes', async () => {
      // Start with light system theme
      mockMatchMedia(false)
      const { result } = renderHook(() => useTheme(), { wrapper })

      await waitFor(() => {
        expect(result.current.loading).toBe(false)
      })

      // Set manual dark theme
      act(() => {
        result.current.setTheme('dark')
      })

      expect(result.current.theme).toBe('dark')
      expect(result.current.effectiveTheme).toBe('dark')

      // Simulate system theme change by calling the registered listeners
      act(() => {
        const event = { matches: true } as MediaQueryListEvent
        matchMediaListeners.forEach((listener) => listener(event))
      })

      // Manual theme should remain unchanged
      expect(result.current.theme).toBe('dark')
      expect(result.current.effectiveTheme).toBe('dark')
    })
  })

  describe('Public status page', () => {
    it("leaves a signed-in user's theme, accent and wallpaper off /status", async () => {
      localStorageMock.setItem('theme', 'dark')
      localStorageMock.setItem('accentColor', '#ff0000')
      localStorageMock.setItem('background', 'https://example.com/wallpaper.jpg')
      window.history.pushState({}, '', '/status')
      const root = document.documentElement
      root.className = ''
      root.removeAttribute('style')

      try {
        renderHook(() => useTheme(), { wrapper })
        await act(async () => {})

        expect(api.getPreferences).not.toHaveBeenCalled()
        expect(root.classList.contains('dark')).toBe(false)
        expect(root.style.getPropertyValue('--color-primary')).toBe('')
        expect(root.style.getPropertyValue('--wallpaper-image')).toBe('')
      } finally {
        window.history.pushState({}, '', '/')
      }
    })
  })
})
