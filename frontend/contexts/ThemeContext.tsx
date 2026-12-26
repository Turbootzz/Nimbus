'use client'

import {
  createContext,
  useContext,
  useEffect,
  useState,
  useCallback,
  useMemo,
  useRef,
  ReactNode,
} from 'react'
import { useTranslations } from 'next-intl'
import { api } from '@/lib/api'
import { isStatusPagePath } from '@/lib/status-page'
import { onDashboardChange } from '@/lib/user-events'
import type { Language } from '@/i18n/locale'
import type {
  PreferencesUpdateRequest,
  CardScale,
  GroupDisplay,
  IconSource,
  LayoutMode,
  StatusChip,
  StatusStrip,
  ThemeFont,
  ThemePreset,
  UserPreferences,
  ViewMode,
} from '@/types'
import {
  applyThemeAttributes,
  parseFont,
  parseIconSource,
  parsePreset,
  presetChange,
  presetForMode,
} from '@/lib/theme-presets'
import { setLayoutMode as storeLayoutMode, settleLayout } from '@/lib/layout-store'
import {
  type Glass,
  defaultGlass,
  glassFromPreferences,
  glassToPreferences,
  glassVariables,
  parseGlass,
  wallpaperUrl,
  withContrast,
  wallpaperTone,
  cardsClashWithTone,
  cardsFollowTone,
  measureWallpaper,
} from '@/lib/wallpaper'

interface ThemeContextType {
  theme: 'light' | 'dark' | 'auto'
  effectiveTheme: 'light' | 'dark' // The actual theme being displayed (resolved from auto)
  accentColor?: string
  background?: string
  openInNewTab: boolean
  enableCardResizing: boolean
  enableServiceGrouping: boolean
  cardScale: CardScale
  viewMode: ViewMode
  glass: Glass
  statusStrip: StatusStrip
  // The user's choice; null follows the layout (resolveGroupDisplay)
  groupDisplay: GroupDisplay | null
  preset: ThemePreset
  font: ThemeFont
  kpiMono: boolean
  iconSource: IconSource
  // Only ever from the API, so it can't reach another user of this browser
  customCss: string
  // Saved language; null follows the browser, undefined until the API answered
  language: Language | null | undefined
  // Picking a mode the preset doesn't have goes back to the default preset
  setTheme: (theme: 'light' | 'dark' | 'auto') => void
  setAccentColor: (color: string | undefined) => void
  setBackground: (background: string | undefined) => void
  setOpenInNewTab: (openInNewTab: boolean) => void
  setEnableCardResizing: (enableCardResizing: boolean) => void
  setEnableServiceGrouping: (enableServiceGrouping: boolean) => void
  setCardScale: (cardScale: CardScale) => void
  setViewMode: (viewMode: ViewMode) => void
  // Merges the change; may raise the dim to keep glass cards readable
  setGlass: (change: Partial<Glass>) => void
  setStatusStrip: (statusStrip: StatusStrip) => void
  setGroupDisplay: (groupDisplay: GroupDisplay) => void
  // Read the layout with useLayoutMode (lib/layout-store), which can't flash
  setLayoutMode: (layoutMode: LayoutMode) => void
  // Sets the mode the preset belongs to and drops a custom accent
  setPreset: (preset: ThemePreset) => void
  setFont: (font: ThemeFont) => void
  setKpiMono: (kpiMono: boolean) => void
  setIconSource: (iconSource: IconSource) => void
  setLanguage: (language: Language | null) => void
  // Saves theme settings the server may refuse (custom CSS, an imported
  // theme) and applies what it stored; resolves to an error message or null
  saveTheme: (update: PreferencesUpdateRequest) => Promise<string | null>
  // Uploads and applies a wallpaper; resolves to an error message or null
  uploadWallpaper: (file: File) => Promise<string | null>
  loading: boolean
}

const ThemeContext = createContext<ThemeContextType | undefined>(undefined)

const noStatusStrip: StatusStrip = { enabled: false, chips: [] }

// How long the dashboard waits for the preferences before it shows with the
// cached or default ones, like the CSS fallback in globals.css
const PREFERENCES_WAIT_MS = 5000

// The settings applyThemePreferences sets. A preset also brings its mode and
// accent, so the first load keeps those with it.
type ThemeSetting = 'preset' | 'font' | 'kpiMono' | 'iconSource' | 'customCss'
const themeSettings: ThemeSetting[] = ['preset', 'font', 'kpiMono', 'iconSource', 'customCss']

// parseGroupDisplay reads the cached choice; anything else is no choice
function parseGroupDisplay(raw: string | null | undefined): GroupDisplay | null {
  return raw === 'tabs' || raw === 'sections' ? raw : null
}

// parseStatusStrip reads the cached strip; off when missing or broken, and
// without chips that aren't chips
function parseStatusStrip(raw: string | null): StatusStrip {
  if (!raw) return noStatusStrip
  try {
    const strip = JSON.parse(raw) as Partial<StatusStrip> | null
    const chips = Array.isArray(strip?.chips)
      ? strip.chips.filter(
          (chip): chip is StatusChip =>
            (chip?.source === 'integration' || chip?.source === 'widget') &&
            typeof chip.id === 'string' &&
            typeof chip.kpi === 'string'
        )
      : []
    return { enabled: strip?.enabled === true, chips }
  } catch {
    return noStatusStrip
  }
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const t = useTranslations('preferences')
  // Initialize with defaults (same for server and client to prevent hydration mismatch)
  const [theme, setThemeState] = useState<'light' | 'dark' | 'auto'>('auto')
  const [systemTheme, setSystemTheme] = useState<'light' | 'dark'>('light')
  const [accentColor, setAccentColorState] = useState<string | undefined>()
  const [background, setBackgroundState] = useState<string | undefined>()
  const [openInNewTab, setOpenInNewTabState] = useState<boolean>(true)
  const [enableCardResizing, setEnableCardResizingState] = useState<boolean>(true)
  const [enableServiceGrouping, setEnableServiceGroupingState] = useState<boolean>(true)
  const [cardScale, setCardScaleState] = useState<CardScale>('medium')
  const [viewMode, setViewModeState] = useState<ViewMode>('grid')
  const [glass, setGlassState] = useState<Glass>(defaultGlass)
  const [statusStrip, setStatusStripState] = useState<StatusStrip>(noStatusStrip)
  const [groupDisplay, setGroupDisplayState] = useState<GroupDisplay | null>(null)
  const [preset, setPresetState] = useState<ThemePreset>('default')
  const [font, setFontState] = useState<ThemeFont>('default')
  const [kpiMono, setKpiMonoState] = useState(false)
  const [iconSource, setIconSourceState] = useState<IconSource>('dashboard-icons-svg')
  const [customCss, setCustomCss] = useState('')
  const [language, setLanguageState] = useState<Language | null | undefined>()
  // False until the cached preferences are read; before that the state holds
  // defaults, and applying them would undo what ThemeScript painted
  const [restored, setRestored] = useState(false)
  const [loading, setLoading] = useState(true)

  // A save is running; not state, which a change right after it would still
  // read as true, and then wait for nothing
  const syncingRef = useRef(false)
  // Ref to store pending updates that arrive while syncing
  const pendingUpdatesRef = useRef<PreferencesUpdateRequest | null>(null)
  // The save on its way to the API, so an upload can wait for it
  const inFlightSaveRef = useRef<Promise<unknown>>(Promise.resolve())
  // Preferences the user changed while the first load was running; that
  // load must not undo them
  const changedRef = useRef(
    new Set<'layout' | 'statusStrip' | 'groupDisplay' | 'language' | ThemeSetting>()
  )
  // Goes up with every change made here or in another tab, so a refresh can tell that what it
  // loaded is outdated
  const editsRef = useRef(0)
  const firstLoadRef = useRef<Promise<void>>(Promise.resolve())
  // Runs while a glass slider moves (setGlass)
  const glassSaveTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  // Resolves when the server has every change made here: the save on its way,
  // the queue it flushes when done, and a slider that has yet to rest
  const settled = useCallback(async () => {
    let older: Promise<unknown> | undefined
    while (glassSaveTimer.current || older !== inFlightSaveRef.current) {
      if (glassSaveTimer.current) await new Promise((resolve) => setTimeout(resolve, 100))
      older = inFlightSaveRef.current
      await older
    }
  }, [])

  // Compute effective theme (resolve 'auto' to actual theme)
  const effectiveTheme = theme === 'auto' ? systemTheme : theme
  // Luminance sample of the wallpaper at that URL; null when it cannot be read
  const [measured, setMeasured] = useState<{ url: string; sample: number[] | null }>()

  // Detect system theme preference and listen for changes
  useEffect(() => {
    const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)')

    // Set initial system theme
    setSystemTheme(mediaQuery.matches ? 'dark' : 'light')

    // Listen for system theme changes
    const handleChange = (e: MediaQueryListEvent) => {
      setSystemTheme(e.matches ? 'dark' : 'light')
    }

    mediaQuery.addEventListener('change', handleChange)
    return () => mediaQuery.removeEventListener('change', handleChange)
  }, [])

  // Sync theme across multiple tabs using storage events
  useEffect(() => {
    const handleStorageChange = (e: StorageEvent) => {
      // Only respond to changes from other tabs (e.storageArea will be set)
      if (!e.storageArea) return

      if (e.key === 'theme' && e.newValue) {
        setThemeState(e.newValue as 'light' | 'dark' | 'auto')
      } else if (e.key === 'accentColor') {
        setAccentColorState(e.newValue || undefined)
      } else if (e.key === 'background') {
        setBackgroundState(e.newValue || undefined)
      } else if (e.key === 'openInNewTab' && e.newValue !== null) {
        setOpenInNewTabState(e.newValue === 'true')
      } else if (e.key === 'enableCardResizing' && e.newValue !== null) {
        setEnableCardResizingState(e.newValue === 'true')
      } else if (e.key === 'enableServiceGrouping' && e.newValue !== null) {
        setEnableServiceGroupingState(e.newValue === 'true')
      } else if (e.key === 'cardScale' && e.newValue) {
        setCardScaleState(e.newValue as CardScale)
      } else if (e.key === 'viewMode' && e.newValue) {
        setViewModeState(e.newValue as ViewMode)
      } else if (e.key === 'statusStrip' && e.newValue) {
        setStatusStripState(parseStatusStrip(e.newValue))
      } else if (e.key === 'groupDisplay') {
        // Newer than a first load that is still running
        changedRef.current.add('groupDisplay')
        setGroupDisplayState(parseGroupDisplay(e.newValue))
      } else if (e.key === 'themePreset') {
        setPresetState(parsePreset(e.newValue))
      } else if (e.key === 'themeFont') {
        setFontState(parseFont(e.newValue))
      } else if (e.key === 'kpiMono') {
        setKpiMonoState(e.newValue === 'true')
      } else if (e.key === 'glass' && e.newValue) {
        const parsed = parseGlass(e.newValue)
        if (parsed) setGlassState(parsed)
      } else return
      editsRef.current++
    }

    window.addEventListener('storage', handleStorageChange)
    return () => window.removeEventListener('storage', handleStorageChange)
  }, [])

  // Preset, font, icon source and custom CSS as the server has them, except
  // the kept ones. The first three are cached for ThemeScript; the CSS never is.
  const applyThemePreferences = useCallback(
    (data: UserPreferences, kept: ReadonlySet<string> = new Set()) => {
      // A preset only exists in its own mode; another client or an imported
      // file may have stored one with a mode it doesn't have
      const apiPreset = presetForMode(parsePreset(data.theme_preset), data.theme_mode || 'auto')
      const apiFont = parseFont(data.theme_font)
      if (!kept.has('preset')) {
        setPresetState(apiPreset)
        localStorage.setItem('themePreset', apiPreset)
      }
      if (!kept.has('font')) {
        setFontState(apiFont)
        localStorage.setItem('themeFont', apiFont)
      }
      if (!kept.has('kpiMono')) {
        setKpiMonoState(data.kpi_mono === true)
        localStorage.setItem('kpiMono', String(data.kpi_mono === true))
      }
      if (!kept.has('iconSource')) setIconSourceState(parseIconSource(data.icon_source))
      if (!kept.has('customCss')) setCustomCss(data.custom_css ?? '')
    },
    []
  )

  // Shows the preferences the server has, except the kept ones. Does nothing
  // when they are outdated by the time they are here.
  const syncPreferences = useCallback(
    async (kept: ReadonlySet<string>, outdated?: () => boolean) => {
      try {
        const response = await api.getPreferences()
        if (outdated?.()) return

        if (response.data) {
          // API data is the source of truth - update state and localStorage
          const apiTheme = response.data.theme_mode || 'auto'
          const apiAccent = response.data.theme_accent_color
          const apiBackground = response.data.theme_background
          const apiOpenInNewTab = response.data.open_in_new_tab ?? true
          const apiEnableCardResizing = response.data.enable_card_resizing ?? true
          const apiEnableServiceGrouping = response.data.enable_service_grouping ?? true
          const apiCardScale = response.data.card_scale ?? 'medium'
          const apiViewMode = response.data.view_mode ?? 'grid'
          const apiGlass = glassFromPreferences(response.data)

          // The mode and accent stay with a preset picked while this loaded
          if (!kept.has('preset')) {
            setThemeState(apiTheme)
            setAccentColorState(apiAccent)
            localStorage.setItem('theme', apiTheme)
            if (apiAccent) {
              localStorage.setItem('accentColor', apiAccent)
            } else {
              localStorage.removeItem('accentColor')
            }
          }
          setBackgroundState(apiBackground)
          setOpenInNewTabState(apiOpenInNewTab)
          setEnableCardResizingState(apiEnableCardResizing)
          setEnableServiceGroupingState(apiEnableServiceGrouping)
          setCardScaleState(apiCardScale)
          setViewModeState(apiViewMode)
          setGlassState(apiGlass)
          applyThemePreferences(response.data, kept)
          if (!kept.has('statusStrip')) {
            const apiStatusStrip = response.data.status_strip ?? noStatusStrip
            setStatusStripState(apiStatusStrip)
            localStorage.setItem('statusStrip', JSON.stringify(apiStatusStrip))
          }
          if (!kept.has('groupDisplay')) {
            const apiGroupDisplay = parseGroupDisplay(response.data.group_display)
            setGroupDisplayState(apiGroupDisplay)
            if (apiGroupDisplay) {
              localStorage.setItem('groupDisplay', apiGroupDisplay)
            } else {
              localStorage.removeItem('groupDisplay')
            }
          }
          if (!kept.has('language')) {
            setLanguageState(response.data.language ?? null)
          }
          // Unless the user already picked one while this was loading
          if (!kept.has('layout')) {
            storeLayoutMode(response.data.layout_mode ?? 'classic')
          }

          // Update localStorage cache with API data
          localStorage.setItem('openInNewTab', String(apiOpenInNewTab))
          localStorage.setItem('enableCardResizing', String(apiEnableCardResizing))
          localStorage.setItem('enableServiceGrouping', String(apiEnableServiceGrouping))
          localStorage.setItem('cardScale', apiCardScale)
          localStorage.setItem('viewMode', apiViewMode)
          localStorage.setItem('glass', JSON.stringify(apiGlass))
          if (apiBackground) {
            localStorage.setItem('background', apiBackground)
          } else {
            localStorage.removeItem('background')
          }
        }
        // If response.error (e.g., 401 Unauthorized), silently use localStorage values
      } catch (error) {
        // Network error or other issue - fall back to localStorage
        if (error instanceof Error) {
          console.warn('Failed to load preferences from API, using localStorage:', error.message)
        } else {
          // Unexpected error type - log and re-throw in development
          console.error('Unexpected error loading preferences:', error)
          if (process.env.NODE_ENV === 'development') throw error
        }
      }
    },
    [applyThemePreferences]
  )

  // Load preferences on mount (from localStorage first, then API)
  useEffect(() => {
    // Visitors of the public status page have no preferences: nothing is
    // read, requested or applied there
    if (isStatusPagePath(window.location.pathname)) return

    // Known now, or not coming (in time): stop holding the dashboard back.
    // A late answer still applies.
    const settle = () => {
      settleLayout()
      setLoading(false)
    }
    const giveUp = setTimeout(settle, PREFERENCES_WAIT_MS)

    const loadPreferences = async () => {
      // Step 1: Load from localStorage immediately (fast, prevents flash)
      const savedTheme = localStorage.getItem('theme') as 'light' | 'dark' | 'auto' | null
      const savedAccent = localStorage.getItem('accentColor')
      const savedBackground = localStorage.getItem('background')
      const savedOpenInNewTab = localStorage.getItem('openInNewTab')
      const savedEnableCardResizing = localStorage.getItem('enableCardResizing')
      const savedEnableServiceGrouping = localStorage.getItem('enableServiceGrouping')
      const savedCardScale = localStorage.getItem('cardScale') as CardScale | null
      const savedViewMode = localStorage.getItem('viewMode') as ViewMode | null
      const savedGlass = parseGlass(localStorage.getItem('glass'))

      if (savedTheme) setThemeState(savedTheme)
      if (savedAccent) setAccentColorState(savedAccent)
      if (savedBackground) setBackgroundState(savedBackground)
      if (savedOpenInNewTab !== null) setOpenInNewTabState(savedOpenInNewTab === 'true')
      if (savedEnableCardResizing !== null)
        setEnableCardResizingState(savedEnableCardResizing === 'true')
      if (savedEnableServiceGrouping !== null)
        setEnableServiceGroupingState(savedEnableServiceGrouping === 'true')
      if (savedCardScale) setCardScaleState(savedCardScale)
      if (savedViewMode) setViewModeState(savedViewMode)
      if (savedGlass) setGlassState(savedGlass)
      setStatusStripState(parseStatusStrip(localStorage.getItem('statusStrip')))
      setGroupDisplayState(parseGroupDisplay(localStorage.getItem('groupDisplay')))
      setPresetState(parsePreset(localStorage.getItem('themePreset')))
      setFontState(parseFont(localStorage.getItem('themeFont')))
      setKpiMonoState(localStorage.getItem('kpiMono') === 'true')
      setRestored(true)

      // Step 2: Try to load from API and sync
      try {
        firstLoadRef.current = syncPreferences(changedRef.current)
        await firstLoadRef.current
      } finally {
        clearTimeout(giveUp)
        settle()
      }
    }

    loadPreferences()
    return () => clearTimeout(giveUp)
  }, [syncPreferences])

  // An AI assistant may have changed the theme or the settings. Never puts
  // back what the user changes in the meantime: then it loads them again, as
  // it does for a next change by the assistant.
  const refreshingRef = useRef(false)
  useEffect(
    () =>
      onDashboardChange(async () => {
        let edits = ++editsRef.current
        if (refreshingRef.current) return
        refreshingRef.current = true
        const outdated = () => edits !== editsRef.current
        try {
          do {
            edits = editsRef.current
            // The first load would put back what it read before the change
            await firstLoadRef.current.catch(() => {})
            await settled()
            await syncPreferences(new Set(), outdated)
          } while (outdated())
        } finally {
          refreshingRef.current = false
        }
      }),
    [settled, syncPreferences]
  )

  // Measure the wallpaper, for the colours of what sits on it.
  // ponytail: measured again on every page load; cache the sample per URL if
  // decoding a big picture ever shows up in a profile
  useEffect(() => {
    const url = wallpaperUrl(background)
    if (!url) return
    let current = true
    measureWallpaper(url).then((sample) => {
      if (current) setMeasured({ url, sample })
    })
    return () => {
      current = false
    }
  }, [background])

  // Apply theme to document
  useEffect(() => {
    if (!restored) return
    const root = document.documentElement

    // Set theme mode based on theme setting
    if (theme === 'auto') {
      // Auto mode: remove manual classes and add auto class
      root.classList.remove('dark', 'light')
      root.classList.add('auto')
    } else if (theme === 'dark') {
      // Manual dark mode
      root.classList.remove('light', 'auto')
      root.classList.add('dark')
    } else {
      // Manual light mode
      root.classList.remove('dark', 'auto')
      root.classList.add('light')
    }

    // Set accent color
    if (accentColor) {
      root.style.setProperty('--color-primary', accentColor)
      root.style.setProperty('--color-primary-hover', accentColor)
      root.style.setProperty('--dark-primary', accentColor)
      root.style.setProperty('--dark-primary-hover', accentColor)
      // White text on a custom accent, also on a preset (styles/themes.css)
      root.style.setProperty('--color-on-primary', '#fff')
    } else {
      root.style.removeProperty('--color-primary')
      root.style.removeProperty('--color-primary-hover')
      root.style.removeProperty('--dark-primary')
      root.style.removeProperty('--dark-primary-hover')
      root.style.removeProperty('--color-on-primary')
    }

    applyThemeAttributes(root, { preset, font, kpiMono })

    // Wallpaper and glass cards go through CSS variables (globals.css).
    // wallpaperUrl only lets http(s) through, so a stored value can't inject
    // another kind of URL. ThemeScript applies the cached copy before React.
    const imageUrl = wallpaperUrl(background)
    const variables = glassVariables(glass, imageUrl)
    // The wallpaper on the page until now: a cached tone belongs to it
    const painted = root.style.getPropertyValue('--wallpaper-image')
    // Lets CSS give text on the wallpaper a surface (globals.css)
    root.toggleAttribute('data-wallpaper', !!imageUrl)
    for (const [name, value] of Object.entries(variables)) {
      root.style.setProperty(name, value)
    }
    // What sits on the wallpaper follows its tone (globals.css). Only the
    // default theme has colours for either tone; a preset stays as it is.
    // Until the first measurement of this page load, what ThemeScript applied
    // from the cache stays, when it is for this wallpaper. Apart from that a
    // wallpaper has no tone until it is measured.
    const cached =
      imageUrl && !measured && preset === 'default' && painted === variables['--wallpaper-image']
    if (!cached) {
      const known = measured?.url === imageUrl && preset === 'default'
      const sample = known ? measured.sample : null
      const { tone, even } = sample
        ? wallpaperTone(sample, glass.wallpaperDim)
        : { tone: null, even: false }
      if (tone) root.setAttribute('data-wallpaper-tone', tone)
      else root.removeAttribute('data-wallpaper-tone')
      root.toggleAttribute('data-wallpaper-even', even)
    }
    // The cards go by the tone on the page, measured or still the cached one,
    // so a change of mode or opacity counts at once
    const shown = root.getAttribute('data-wallpaper-tone')
    const tone = preset === 'default' && (shown === 'dark' || shown === 'light') ? shown : null
    root.toggleAttribute('data-tone-cards', cardsFollowTone(tone, effectiveTheme, glass))
    root.toggleAttribute('data-tone-clash', cardsClashWithTone(tone, effectiveTheme, glass))
    localStorage.setItem(
      'glassVars',
      JSON.stringify({
        ...variables,
        tone: root.getAttribute('data-wallpaper-tone'),
        even: root.hasAttribute('data-wallpaper-even'),
        toneCards: root.hasAttribute('data-tone-cards'),
        clash: root.hasAttribute('data-tone-clash'),
      })
    )
  }, [
    restored,
    theme,
    effectiveTheme,
    accentColor,
    background,
    glass,
    preset,
    font,
    kpiMono,
    measured,
  ])

  // Helper to update localStorage for a set of preference updates
  const updateLocalStorage = (updates: PreferencesUpdateRequest) => {
    if (updates.theme_mode) localStorage.setItem('theme', updates.theme_mode)
    if (updates.open_in_new_tab !== undefined) {
      localStorage.setItem('openInNewTab', String(updates.open_in_new_tab))
    }
    if (updates.enable_card_resizing !== undefined) {
      localStorage.setItem('enableCardResizing', String(updates.enable_card_resizing))
    }
    if (updates.enable_service_grouping !== undefined) {
      localStorage.setItem('enableServiceGrouping', String(updates.enable_service_grouping))
    }
    if (updates.card_scale) localStorage.setItem('cardScale', updates.card_scale)
    if (updates.view_mode) localStorage.setItem('viewMode', updates.view_mode)
    if (updates.group_display) localStorage.setItem('groupDisplay', updates.group_display)
    if (updates.theme_preset) localStorage.setItem('themePreset', updates.theme_preset)
    if (updates.theme_font) localStorage.setItem('themeFont', updates.theme_font)
    if (updates.kpi_mono !== undefined) localStorage.setItem('kpiMono', String(updates.kpi_mono))
    if (updates.status_strip) {
      localStorage.setItem('statusStrip', JSON.stringify(updates.status_strip))
    }
    if (updates.theme_accent_color !== undefined) {
      if (updates.theme_accent_color) {
        localStorage.setItem('accentColor', updates.theme_accent_color)
      } else {
        localStorage.removeItem('accentColor')
      }
    }
    if (updates.theme_background !== undefined) {
      if (updates.theme_background) {
        localStorage.setItem('background', updates.theme_background)
      } else {
        localStorage.removeItem('background')
      }
    }
  }

  // Save preferences to API and localStorage
  const savePreferences = useCallback(async (updates: PreferencesUpdateRequest) => {
    editsRef.current++
    // Always update localStorage immediately for instant UI feedback
    updateLocalStorage(updates)

    // If already syncing, merge updates into pending queue
    if (syncingRef.current) {
      pendingUpdatesRef.current = {
        ...(pendingUpdatesRef.current ?? {}),
        ...updates,
      }
      return
    }

    syncingRef.current = true
    try {
      // Save to API
      const request = api.updatePreferences(updates)
      inFlightSaveRef.current = request.catch(() => undefined)
      const response = await request

      if (response.error) {
        console.warn('Failed to save preferences to API:', response.error.message)
      }
    } catch (error) {
      console.error('Error saving preferences:', error)
    } finally {
      syncingRef.current = false

      // If updates arrived while we were syncing, flush them now
      const pending = pendingUpdatesRef.current
      if (pending && Object.keys(pending).length > 0) {
        pendingUpdatesRef.current = null
        savePreferences(pending)
      }
    }
  }, [])

  // Setters that update local state and sync to API
  const setTheme = useCallback(
    (v: 'light' | 'dark' | 'auto') => {
      changedRef.current.add('preset')
      setThemeState(v)
      // Always saved with the mode, so the server never keeps a preset in
      // a mode it doesn't have
      const kept = presetForMode(preset, v)
      setPresetState(kept)
      savePreferences({ theme_mode: v, theme_preset: kept })
    },
    [savePreferences, preset]
  )

  const setPreset = useCallback(
    (v: ThemePreset) => {
      const change = presetChange(v)
      changedRef.current.add('preset')
      setPresetState(v)
      if (change.theme_mode) setThemeState(change.theme_mode)
      if (change.theme_accent_color === null) setAccentColorState(undefined)
      savePreferences(change)
    },
    [savePreferences]
  )

  const setFont = useCallback(
    (v: ThemeFont) => {
      changedRef.current.add('font')
      setFontState(v)
      savePreferences({ theme_font: v })
    },
    [savePreferences]
  )

  const setKpiMono = useCallback(
    (v: boolean) => {
      changedRef.current.add('kpiMono')
      setKpiMonoState(v)
      savePreferences({ kpi_mono: v })
    },
    [savePreferences]
  )

  const setIconSource = useCallback(
    (v: IconSource) => {
      changedRef.current.add('iconSource')
      setIconSourceState(v)
      savePreferences({ icon_source: v })
    },
    [savePreferences]
  )

  const saveTheme = useCallback(
    async (update: PreferencesUpdateRequest) => {
      // Or an older change could land after this one and undo it
      await settled()
      editsRef.current++
      const request = api.updatePreferences(update)
      inFlightSaveRef.current = request.catch(() => undefined)
      const response = await request
      if (response.error || !response.data) {
        const fields = Object.values(response.error?.fields ?? {})
        return fields.join('. ') || response.error?.message || t('saveThemeFailed')
      }
      const data = response.data
      // Newer than a first load that is still running
      themeSettings.forEach((setting) => changedRef.current.add(setting))
      const glass = glassFromPreferences(data)
      setThemeState(data.theme_mode || 'auto')
      setAccentColorState(data.theme_accent_color)
      setGlassState(glass)
      applyThemePreferences(data)
      updateLocalStorage({
        theme_mode: data.theme_mode,
        theme_accent_color: data.theme_accent_color ?? null,
      })
      localStorage.setItem('glass', JSON.stringify(glass))
      return null
    },
    [applyThemePreferences, settled, t]
  )

  const setAccentColor = useCallback(
    (v: string | undefined) => {
      setAccentColorState(v)
      savePreferences({ theme_accent_color: v ?? null })
    },
    [savePreferences]
  )

  const setBackground = useCallback(
    (v: string | undefined) => {
      setBackgroundState(v)
      savePreferences({ theme_background: v ?? null })
    },
    [savePreferences]
  )

  const setOpenInNewTab = useCallback(
    (v: boolean) => {
      setOpenInNewTabState(v)
      savePreferences({ open_in_new_tab: v })
    },
    [savePreferences]
  )

  const setEnableCardResizing = useCallback(
    (v: boolean) => {
      setEnableCardResizingState(v)
      savePreferences({ enable_card_resizing: v })
    },
    [savePreferences]
  )

  const setEnableServiceGrouping = useCallback(
    (v: boolean) => {
      setEnableServiceGroupingState(v)
      savePreferences({ enable_service_grouping: v })
    },
    [savePreferences]
  )

  const setCardScale = useCallback(
    (v: CardScale) => {
      setCardScaleState(v)
      savePreferences({ card_scale: v })
    },
    [savePreferences]
  )

  const setViewMode = useCallback(
    (v: ViewMode) => {
      setViewModeState(v)
      savePreferences({ view_mode: v })
    },
    [savePreferences]
  )

  // A slider fires on every step; the page follows at once, the save waits
  // until the slider rests
  const setGlass = useCallback(
    (change: Partial<Glass>) => {
      editsRef.current++
      const next = withContrast({ ...glass, ...change })
      setGlassState(next)
      localStorage.setItem('glass', JSON.stringify(next))
      clearTimeout(glassSaveTimer.current)
      // All four at once, so the cached copy is always complete
      glassSaveTimer.current = setTimeout(() => {
        glassSaveTimer.current = undefined
        savePreferences(glassToPreferences(next))
      }, 300)
    },
    [glass, savePreferences]
  )

  const uploadWallpaper = useCallback(
    async (file: File) => {
      // A queued background change would overwrite the upload when it flushes,
      // and one on its way could reach the server after it
      if (pendingUpdatesRef.current) delete pendingUpdatesRef.current.theme_background
      await inFlightSaveRef.current
      const response = await api.uploadWallpaper(file)
      if (response.error || !response.data?.theme_background) {
        return response.error?.message ?? t('uploadWallpaperFailed')
      }
      editsRef.current++
      setBackgroundState(response.data.theme_background)
      localStorage.setItem('background', response.data.theme_background)
      return null
    },
    [t]
  )

  const setStatusStrip = useCallback(
    (v: StatusStrip) => {
      changedRef.current.add('statusStrip')
      setStatusStripState(v)
      savePreferences({ status_strip: v })
    },
    [savePreferences]
  )

  const setGroupDisplay = useCallback(
    (v: GroupDisplay) => {
      changedRef.current.add('groupDisplay')
      setGroupDisplayState(v)
      savePreferences({ group_display: v })
    },
    [savePreferences]
  )

  const setLanguage = useCallback(
    (v: Language | null) => {
      changedRef.current.add('language')
      setLanguageState(v)
      savePreferences({ language: v })
    },
    [savePreferences]
  )

  const setLayoutMode = useCallback(
    (v: LayoutMode) => {
      changedRef.current.add('layout')
      storeLayoutMode(v)
      savePreferences({ layout_mode: v })
    },
    [savePreferences]
  )

  const value = useMemo(
    () => ({
      theme,
      effectiveTheme,
      accentColor,
      background,
      openInNewTab,
      enableCardResizing,
      enableServiceGrouping,
      cardScale,
      viewMode,
      glass,
      statusStrip,
      groupDisplay,
      preset,
      font,
      kpiMono,
      iconSource,
      customCss,
      language,
      setTheme,
      setAccentColor,
      setBackground,
      setOpenInNewTab,
      setEnableCardResizing,
      setEnableServiceGrouping,
      setCardScale,
      setViewMode,
      setGlass,
      setStatusStrip,
      setGroupDisplay,
      setLayoutMode,
      setPreset,
      setFont,
      setKpiMono,
      setIconSource,
      setLanguage,
      saveTheme,
      uploadWallpaper,
      loading,
    }),
    [
      theme,
      effectiveTheme,
      accentColor,
      background,
      openInNewTab,
      enableCardResizing,
      enableServiceGrouping,
      cardScale,
      viewMode,
      glass,
      statusStrip,
      groupDisplay,
      preset,
      font,
      kpiMono,
      iconSource,
      customCss,
      language,
      setTheme,
      setAccentColor,
      setBackground,
      setOpenInNewTab,
      setEnableCardResizing,
      setEnableServiceGrouping,
      setCardScale,
      setViewMode,
      setGlass,
      setStatusStrip,
      setGroupDisplay,
      setLayoutMode,
      setPreset,
      setFont,
      setKpiMono,
      setIconSource,
      setLanguage,
      saveTheme,
      uploadWallpaper,
      loading,
    ]
  )

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme() {
  const context = useContext(ThemeContext)
  if (context === undefined) {
    throw new Error('useTheme must be used within a ThemeProvider')
  }
  return context
}
