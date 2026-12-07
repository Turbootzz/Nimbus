import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  applyThemeAttributes,
  parseFont,
  parsePreset,
  presetChange,
  presetForMode,
  themePresets,
} from '@/lib/theme-presets'

const css = readFileSync(join(process.cwd(), 'styles/themes.css'), 'utf8')
const globals = readFileSync(join(process.cwd(), 'styles/globals.css'), 'utf8')

const presetBlock = (id: string) => {
  const start = css.indexOf(`:root[data-preset='${id}'],\n[data-preset='${id}'] {`)
  return start === -1 ? '' : css.slice(start, css.indexOf('}', start))
}

// WCAG contrast ratio of two #rrggbb colours
function contrast(a: string, b: string) {
  const luminance = (hex: string) => {
    const [r, g, b] = [1, 3, 5].map((i) => {
      const c = parseInt(hex.slice(i, i + 2), 16) / 255
      return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
    })
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (light + 0.05) / (dark + 0.05)
}

describe('theme presets', () => {
  it('defines every colour token of globals.css in every preset', () => {
    const root = globals.slice(globals.indexOf(':root {'), globals.indexOf('/* Dark mode color'))
    const tokens = [...root.matchAll(/(--color-[a-z-]+):/g)].map((match) => match[1])
    expect(tokens).toHaveLength(17)

    for (const preset of themePresets.filter((p) => p.mode)) {
      const block = presetBlock(preset.id)
      expect(block, preset.id).not.toBe('')
      for (const token of [...tokens, '--color-on-primary']) {
        expect(block, `${preset.id} ${token}`).toContain(`${token}:`)
      }
    }
    // No block without an entry in the list, and none for default
    const blocks = [...css.matchAll(/^:root\[data-preset='([a-z-]+)'\]/gm)].map((m) => m[1])
    expect(blocks).toEqual(themePresets.filter((p) => p.mode).map((p) => p.id))
  })

  it('text on a status colour reads at 4.5:1 or more in every preset', () => {
    for (const status of ['success', 'warning', 'error', 'info']) {
      for (const preset of themePresets.filter((p) => p.mode)) {
        const block = presetBlock(preset.id)
        const token = (name: string) => block.match(new RegExp(`${name}: (#[0-9a-f]{6});`))?.[1]
        // The text colour the rule below resolves to
        const text = token(`--color-on-${status}`) ?? token('--color-background')
        const ratio = contrast(text!, token(`--color-${status}`)!)
        expect.soft(ratio, `${preset.id} ${status}`).toBeGreaterThanOrEqual(4.5)
      }
      expect(css).toContain(
        `[data-preset] .bg-${status}.text-white {\n  color: var(--color-on-${status}, var(--color-background));`
      )
    }
  })

  it('grey text on a see-through surface: the theme grey at 100%, a quarter of it from 80% down', () => {
    const share = globals.match(
      /--grey-share: clamp\((\d+)%, \(var\(--card-opacity, 100%\) - (\d+)%\) \* ([\d.]+) \+ (\d+)%, (\d+)%\);/
    )
    expect(share).not.toBeNull()
    const [min, knee, slope, base, max] = share!.slice(1).map(Number)
    const at = (opacity: number) => Math.min(Math.max((opacity - knee) * slope + base, min), max)
    // 100% is the default: nothing may change there
    expect([100, 90, 80, 0].map(at)).toEqual([100, 62.5, 25, 25])

    const utility = (name: string) => {
      const start = globals.indexOf(`@utility ${name} {`)
      return globals.slice(start, globals.indexOf('\n}', start))
    }
    for (const name of ['glass-card', 'wallpaper-surface']) {
      expect(utility(name), name).toContain('@apply wallpaper-text;')
    }
    // Only with a wallpaper, mixed from the theme's own greys, not inside fields and dialogs
    const rule = utility('wallpaper-text')
    expect(rule).toContain('html[data-wallpaper] & {')
    for (const grey of ['secondary', 'muted']) {
      expect(rule).toContain(`var(--solid-text-${grey}) var(--grey-share),`)
      expect(rule).toContain(`--color-text-${grey}: var(--solid-text-${grey});`)
      expect(globals).toContain(`  --solid-text-${grey}: var(--color-text-${grey});`)
    }
    expect(rule).toContain(":is(input, textarea, select, [role='dialog'], [role='alertdialog'])")
  })

  it('a surface that follows the wallpaper takes the default colours of its tone', () => {
    const block = (tone: string) => {
      const selector =
        `  html[data-tone-cards][data-wallpaper-tone='${tone}']\n` +
        `    :is(.glass-card, .wallpaper-surface, .wallpaper-panel, [data-chrome]),\n` +
        `  html[data-wallpaper-even][data-wallpaper-tone='${tone}'] .wallpaper-panel {`
      const start = globals.indexOf(selector)
      expect(start, tone).not.toBe(-1)
      return globals.slice(start, globals.indexOf('}', start))
    }
    const root = globals.slice(globals.indexOf(':root {'), globals.indexOf('/* Dark mode color'))
    const value = (css: string, name: string) => css.match(new RegExp(`${name}: ([^;]+);`))?.[1]
    // The greys go in twice: wallpaper-text mixes from --solid-text-*, and a
    // bar around the page, which has no wallpaper-text, reads --color-text-*
    const names = [
      ['background', '--color-background'],
      ['foreground', '--color-foreground'],
      ['primary-light', '--color-primary-light'],
      ['card', '--color-card'],
      ['card-border', '--color-card-border'],
      ['card-hover', '--color-card-hover'],
      ['sidebar', '--color-sidebar'],
      ['sidebar-border', '--color-sidebar-border'],
      ['text-primary', '--color-text-primary'],
      ['text-secondary', '--solid-text-secondary'],
      ['text-muted', '--solid-text-muted'],
      ['text-secondary', '--color-text-secondary'],
      ['text-muted', '--color-text-muted'],
    ]
    for (const [token, name] of names) {
      expect(value(block('dark'), name), token).toBe(`var(--dark-${token})`)
      expect(value(block('light'), name), token).toBe(value(root, `--color-${token}`))
    }
  })

  it('coloured text on a card that clashes with the wallpaper moves to the text colour', () => {
    const start = globals.indexOf('html[data-tone-clash] :is(.glass-card, .wallpaper-surface) {')
    expect(start).not.toBe(-1)
    // Outside the layers, or the text colour class on the element would win
    expect(start).toBeGreaterThan(globals.lastIndexOf('@layer base {'))
    expect(globals.slice(globals.lastIndexOf('@layer base {'), start)).toContain('\n}\n')
    const block = globals.slice(start, globals.indexOf('\n}\n', start))
    for (const colour of ['success', 'warning', 'error', 'info', 'primary']) {
      expect(block).toContain(
        `&.text-${colour},\n  & .text-${colour} {\n    color: color-mix(in srgb, var(--color-${colour}) var(--grey-share), var(--color-text-primary));`
      )
    }
    // A filled icon is read by its hue and keeps it
    for (const colour of ['success', 'warning', 'error']) {
      expect(block).toContain(
        `& :is(.text-${colour} svg, svg.text-${colour})[fill='currentColor'] {\n    color: var(--color-${colour});`
      )
    }
  })

  it('a preset brings its mode and accent; default only drops the preset', () => {
    expect(presetChange('nord')).toEqual({
      theme_preset: 'nord',
      theme_mode: 'dark',
      theme_accent_color: null,
    })
    expect(presetChange('catppuccin-latte').theme_mode).toBe('light')
    expect(presetChange('default')).toEqual({ theme_preset: 'default' })
  })

  it('a preset only survives its own mode', () => {
    expect(presetForMode('nord', 'dark')).toBe('nord')
    expect(presetForMode('nord', 'light')).toBe('default')
    expect(presetForMode('nord', 'auto')).toBe('default')
    expect(presetForMode('default', 'light')).toBe('default')
  })

  it('reads stored values and falls back on unknown ones', () => {
    expect(parsePreset('dracula')).toBe('dracula')
    expect(parsePreset('"><script>')).toBe('default')
    expect(parsePreset(null)).toBe('default')
    expect(parseFont('inter')).toBe('inter')
    expect(parseFont('comic-sans')).toBe('default')
  })

  it('sets the attributes the CSS reads, and none for the defaults', () => {
    const root = document.createElement('html')
    applyThemeAttributes(root, { preset: 'nord', font: 'inter', kpiMono: true })
    expect(root.getAttribute('data-preset')).toBe('nord')
    expect(root.getAttribute('data-font')).toBe('inter')
    expect(root.hasAttribute('data-kpi-mono')).toBe(true)

    applyThemeAttributes(root, { preset: 'default', font: 'default', kpiMono: false })
    expect(root.attributes).toHaveLength(0)
  })
})
