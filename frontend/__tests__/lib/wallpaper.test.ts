import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  cardsClashWithTone,
  cardsFollowTone,
  defaultGlass,
  glassVariables,
  isUploadedWallpaper,
  luminances,
  measureWallpaper,
  parseGlass,
  wallpaperTone,
  withContrast,
} from '@/lib/wallpaper'

describe('wallpaper helpers', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('reads a cached copy and falls back on broken values', () => {
    expect(parseGlass(null)).toBeNull()
    expect(parseGlass('{oops')).toBeNull()
    expect(parseGlass('{"wallpaperBlur":4,"cardOpacity":"1px; x"}')).toEqual({
      ...defaultGlass,
      wallpaperBlur: 4,
    })
  })

  it('only dims and blurs when there is something to dim or blur', () => {
    expect(glassVariables(defaultGlass, null)).toEqual({
      '--wallpaper-image': 'none',
      '--wallpaper-blur': '0px',
      '--wallpaper-dim': '0',
      '--card-opacity': '100%',
      '--card-backdrop': 'none',
    })
    const vars = glassVariables({ ...defaultGlass, wallpaperDim: 45 }, 'https://a.test/bg.jpg')
    expect(vars['--wallpaper-dim']).toBe('0.45')
  })

  it('raises the dim only for see-through cards', () => {
    expect(withContrast({ ...defaultGlass, cardOpacity: 59 }).wallpaperDim).toBe(30)
    expect(withContrast({ ...defaultGlass, cardOpacity: 59, wallpaperDim: 50 }).wallpaperDim).toBe(
      50
    )
    expect(withContrast({ ...defaultGlass, cardOpacity: 60 }).wallpaperDim).toBe(0)
  })

  it('tells a dark wallpaper from a light one, under its dim', () => {
    const [black, white] = luminances([0, 0, 0, 255, 255, 255, 255, 255])!
    expect(black).toBe(0)
    expect(white).toBeCloseTo(1)
    // The page shows through a see-through picture: nothing to go by
    expect(luminances([0, 0, 0, 255, 0, 0, 0, 0])).toBeNull()

    expect(wallpaperTone([0.05, 0.02], 0)).toEqual({ tone: 'dark', even: true })
    expect(wallpaperTone([0.5, 0.9], 0)).toEqual({ tone: 'light', even: true })
    // Bright enough for dark text, until the dim takes that away
    expect(wallpaperTone([0.3], 0).tone).toBe('light')
    expect(wallpaperTone([0.3], 30).tone).toBe('dark')
  })

  it('calls a wallpaper even only when nearly all of it has its tone', () => {
    // 100 pixels, so many of them bright and the rest dark
    const picture = (bright: number) => [
      ...Array<number>(bright).fill(0.8),
      ...Array<number>(100 - bright).fill(0.01),
    ]
    expect(wallpaperTone(picture(5), 0)).toEqual({ tone: 'dark', even: true })
    expect(wallpaperTone(picture(6), 0)).toEqual({ tone: 'dark', even: false })
    expect(wallpaperTone(picture(94), 0)).toEqual({ tone: 'light', even: false })
    expect(wallpaperTone(picture(95), 0)).toEqual({ tone: 'light', even: true })
  })

  it('lets only see-through cards follow a wallpaper of the other tone', () => {
    const glass = { ...defaultGlass, cardOpacity: 59 }
    expect(cardsFollowTone('dark', 'light', glass)).toBe(true)
    expect(cardsFollowTone('light', 'dark', glass)).toBe(true)
    expect(cardsFollowTone('dark', 'dark', glass)).toBe(false)
    expect(cardsFollowTone(null, 'light', glass)).toBe(false)
    expect(cardsFollowTone('dark', 'light', { ...glass, cardOpacity: 60 })).toBe(false)
  })

  it('sees cards that keep the mode over a wallpaper of the other tone', () => {
    const solid = { ...defaultGlass, cardOpacity: 60 }
    expect(cardsClashWithTone('dark', 'light', solid)).toBe(true)
    expect(cardsClashWithTone('light', 'dark', solid)).toBe(true)
    // The same tone, no measured tone, or cards that follow the wallpaper
    expect(cardsClashWithTone('dark', 'dark', solid)).toBe(false)
    expect(cardsClashWithTone(null, 'light', solid)).toBe(false)
    expect(cardsClashWithTone('dark', 'light', { ...solid, cardOpacity: 59 })).toBe(false)
    // A solid card shows nothing of the wallpaper
    expect(cardsClashWithTone('dark', 'light', { ...solid, cardOpacity: 99 })).toBe(true)
    expect(cardsClashWithTone('dark', 'light', { ...solid, cardOpacity: 100 })).toBe(false)
  })

  // An Image that fires the given event as soon as it gets a URL
  const stubImage = (event: 'onerror' | 'onload') =>
    vi.stubGlobal(
      'Image',
      class {
        onerror?: () => void
        onload?: () => void
        set src(_: string) {
          queueMicrotask(() => this[event]?.())
        }
      }
    )

  it('has no sample of a wallpaper it cannot read', async () => {
    // A picture that fails to load, and one that loads where there is no
    // canvas to draw it on (happy-dom has none)
    for (const event of ['onerror', 'onload'] as const) {
      stubImage(event)
      await expect(measureWallpaper('https://a.test/bg.jpg')).resolves.toBeNull()
    }
  })

  it('does not sample a GIF, which can move on from its first frame', async () => {
    const loaded = vi.fn()
    vi.stubGlobal(
      'Image',
      class {
        set src(url: string) {
          loaded(url)
        }
      }
    )
    await expect(measureWallpaper('https://a.test/bg.gif')).resolves.toBeNull()
    await expect(measureWallpaper('https://a.test/BG.GIF?v=2')).resolves.toBeNull()
    expect(loaded).not.toHaveBeenCalled()
  })

  it('samples a wallpaper through a small canvas', async () => {
    stubImage('onload')
    const drawImage = vi.fn()
    const getImageData = vi.fn(() => ({ data: [255, 255, 255, 255, 0, 0, 0, 255] }))
    const create = document.createElement.bind(document)
    vi.spyOn(document, 'createElement').mockImplementation((tag: string) =>
      tag === 'canvas'
        ? ({ getContext: () => ({ drawImage, getImageData }) } as unknown as HTMLElement)
        : create(tag)
    )

    const sample = await measureWallpaper('https://a.test/bg.jpg')
    expect(sample?.[0]).toBeCloseTo(1)
    expect(sample?.[1]).toBe(0)
    expect(drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 32, 32)
    expect(getImageData).toHaveBeenCalledWith(0, 0, 32, 32)
  })

  it('tells uploads from URLs', () => {
    expect(isUploadedWallpaper('/uploads/wallpapers/a.png')).toBe(true)
    expect(isUploadedWallpaper('https://a.test/uploads/wallpapers/a.png')).toBe(false)
    expect(isUploadedWallpaper(undefined)).toBe(false)
  })
})
