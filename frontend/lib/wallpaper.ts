import { uploadUrl } from '@/lib/utils/api-url'

// Wallpaper and glass card settings, in the units of the preferences API
export interface Glass {
  wallpaperBlur: number // px
  wallpaperDim: number // %
  cardOpacity: number // %
  cardBlur: number // px
}

export const defaultGlass: Glass = {
  wallpaperBlur: 0,
  wallpaperDim: 0,
  cardOpacity: 100,
  cardBlur: 0,
}

// Matches MaxWallpaperSize in the backend
export const MAX_WALLPAPER_BYTES = 8 * 1024 * 1024

// Translucent cards need a dimmed wallpaper to stay readable
export const MIN_DIM_FOR_GLASS = 30
const GLASS_OPACITY_THRESHOLD = 60

// withContrast raises the dim when cards are see-through enough to need it
export function withContrast(glass: Glass): Glass {
  if (glass.cardOpacity < GLASS_OPACITY_THRESHOLD && glass.wallpaperDim < MIN_DIM_FOR_GLASS) {
    return { ...glass, wallpaperDim: MIN_DIM_FOR_GLASS }
  }
  return glass
}

export type WallpaperTone = 'dark' | 'light'

// At this luminance (WCAG) white and black text contrast equally with it
const TONE_LIMIT = 0.179
// Where the tone's text colour still reads at 3:1 on the picture
const readable = {
  dark: (luminance: number) => luminance <= 0.3,
  light: (luminance: number) => luminance >= 0.1,
}
// The share of the picture that must be readable for text without a surface
const EVEN_SHARE = 0.95

// luminances of RGBA pixels, as canvas image data holds them: 0 to 1 each.
// null for a picture with see-through parts: the page shows through there,
// so the picture alone does not say what text sits on.
export function luminances(pixels: ArrayLike<number>): number[] | null {
  const linear = (channel: number) => {
    const c = channel / 255
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }
  const result: number[] = []
  for (let i = 0; i + 3 < pixels.length; i += 4) {
    if (pixels[i + 3] < 255) return null
    result.push(
      0.2126 * linear(pixels[i]) + 0.7152 * linear(pixels[i + 1]) + 0.0722 * linear(pixels[i + 2])
    )
  }
  return result
}

// wallpaperTone reads a measured wallpaper as it is shown, under its dim (%).
// tone: light text reads on 'dark', dark text on 'light'. even: nearly all of
// the picture has that tone, so text needs no surface under it.
export function wallpaperTone(
  sample: number[],
  dim: number
): { tone: WallpaperTone; even: boolean } {
  // ponytail: the dim scales the stored colour, not the light. A gamma of 2.2
  // is close enough for a yes or no; measure the dimmed pixels if it is not.
  const shown = sample.map((luminance) => luminance * (1 - dim / 100) ** 2.2)
  const mean = shown.reduce((sum, luminance) => sum + luminance, 0) / shown.length
  const tone = mean <= TONE_LIMIT ? 'dark' : 'light'
  return { tone, even: shown.filter(readable[tone]).length >= EVEN_SHARE * shown.length }
}

// cardsFollowTone: see-through cards take the wallpaper's tone when it is
// the opposite of the theme's, from the opacity that also dims the wallpaper
export function cardsFollowTone(
  tone: WallpaperTone | null,
  theme: WallpaperTone,
  glass: Glass
): boolean {
  return tone !== null && tone !== theme && glass.cardOpacity < GLASS_OPACITY_THRESHOLD
}

// cardsClashWithTone: see-through cards that keep the theme's colours over a
// wallpaper of the opposite tone. Those turn mid-grey, and coloured text
// sinks into them. A solid card shows nothing of the wallpaper.
export function cardsClashWithTone(
  tone: WallpaperTone | null,
  theme: WallpaperTone,
  glass: Glass
): boolean {
  return (
    tone !== null &&
    tone !== theme &&
    glass.cardOpacity < 100 &&
    !cardsFollowTone(tone, theme, glass)
  )
}

// measureWallpaper loads the picture and gives the luminance of a small
// sample of it, or null when there is nothing to go by: a broken image, no
// canvas, another site that does not allow reading it (CORS), a picture with
// see-through parts, or a GIF, which can change after the one frame a canvas
// reads
export function measureWallpaper(url: string): Promise<number[] | null> {
  if (/\.gif($|[?#])/i.test(url)) return Promise.resolve(null)
  return new Promise((resolve) => {
    const image = new Image()
    image.crossOrigin = 'anonymous'
    image.onerror = () => resolve(null)
    image.onload = () => {
      try {
        const size = 32
        const canvas = document.createElement('canvas')
        canvas.width = canvas.height = size
        const context = canvas.getContext('2d')
        if (!context) return resolve(null)
        context.imageSmoothingQuality = 'high'
        context.drawImage(image, 0, 0, size, size)
        resolve(luminances(context.getImageData(0, 0, size, size).data))
      } catch {
        resolve(null)
      }
    }
    image.src = url
  })
}

// wallpaperUrl turns a theme_background into an absolute http(s) URL, or
// null. Uploaded wallpapers are a path on the API server.
export function wallpaperUrl(background: string | undefined): string | null {
  if (!background) return null
  try {
    const url = new URL(uploadUrl(background), window.location.href)
    return url.protocol === 'http:' || url.protocol === 'https:' ? url.href : null
  } catch {
    return null
  }
}

// isUploadedWallpaper tells an uploaded image from a URL the user typed
export function isUploadedWallpaper(background: string | undefined): boolean {
  return !!background?.startsWith('/uploads/wallpapers/')
}

// glassVariables are the CSS custom properties globals.css reads. The dim
// only applies on top of a wallpaper; the card backdrop filter is left out
// at 0, since any backdrop-filter changes how fixed children are placed.
export function glassVariables(glass: Glass, imageUrl: string | null): Record<string, string> {
  return {
    '--wallpaper-image': imageUrl ? `url("${imageUrl}")` : 'none',
    '--wallpaper-blur': `${glass.wallpaperBlur}px`,
    '--wallpaper-dim': imageUrl ? String(glass.wallpaperDim / 100) : '0',
    '--card-opacity': `${glass.cardOpacity}%`,
    '--card-backdrop': glass.cardBlur > 0 ? `blur(${glass.cardBlur}px)` : 'none',
  }
}

interface GlassPreferences {
  wallpaper_blur?: number
  wallpaper_dim?: number
  card_opacity?: number
  card_blur?: number
}

export function glassFromPreferences(p: GlassPreferences): Glass {
  return {
    wallpaperBlur: p.wallpaper_blur ?? defaultGlass.wallpaperBlur,
    wallpaperDim: p.wallpaper_dim ?? defaultGlass.wallpaperDim,
    cardOpacity: p.card_opacity ?? defaultGlass.cardOpacity,
    cardBlur: p.card_blur ?? defaultGlass.cardBlur,
  }
}

export function glassToPreferences(glass: Glass): Required<GlassPreferences> {
  return {
    wallpaper_blur: glass.wallpaperBlur,
    wallpaper_dim: glass.wallpaperDim,
    card_opacity: glass.cardOpacity,
    card_blur: glass.cardBlur,
  }
}

// parseGlass reads the copy cached in localStorage; null when missing or broken
export function parseGlass(raw: string | null): Glass | null {
  if (!raw) return null
  try {
    const cached = JSON.parse(raw) as Record<keyof Glass, unknown>
    const number = (value: unknown, fallback: number) =>
      typeof value === 'number' && Number.isFinite(value) ? value : fallback
    return {
      wallpaperBlur: number(cached.wallpaperBlur, defaultGlass.wallpaperBlur),
      wallpaperDim: number(cached.wallpaperDim, defaultGlass.wallpaperDim),
      cardOpacity: number(cached.cardOpacity, defaultGlass.cardOpacity),
      cardBlur: number(cached.cardBlur, defaultGlass.cardBlur),
    }
  } catch {
    return null
  }
}
