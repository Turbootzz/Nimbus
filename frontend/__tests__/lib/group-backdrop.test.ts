import { beforeEach, describe, expect, it } from 'vitest'
import {
  BACKDROPS,
  backdropStops,
  partnerHue,
  resetBackdrop,
  setBackdrop,
  toLch,
} from '@/lib/group-backdrop'

// "oklch(L C H)" as its three numbers
const parts = (color: string) => color.match(/[\d.]+/g)!.map(Number)

describe('the color of a group, read', () => {
  it('reads a hex color as lightness, chroma and hue', () => {
    const blue = toLch('#3b82f6')!
    expect(blue.l).toBeCloseTo(0.623, 2)
    expect(blue.c).toBeCloseTo(0.188, 2)
    expect(blue.h).toBeCloseTo(259.8, 0)
    expect(toLch('#000')).toEqual({ l: 0, c: 0, h: 0 })
    expect(toLch('#FFFFFF')!.l).toBeCloseTo(1, 3)
    expect(toLch('#fff')!.c).toBeLessThan(0.001)
    // The short form is the long one
    expect(toLch('#f00')).toEqual(toLch('#ff0000'))
    expect(toLch(' #3B82F6 ')).toEqual(blue)
  })

  it('reads nothing else', () => {
    for (const color of [undefined, '', 'red', '#12', '#12345', '#gggggg', 'rgb(1,2,3)']) {
      expect(toLch(color), String(color)).toBeNull()
      expect(backdropStops(color, 'contrast')).toBeNull()
    }
  })
})

describe('the color a gradient ends on', () => {
  it('goes from the cool colors to a warm one, and from the warm ones to a cool one', () => {
    // Violet to amber, blue to orange
    expect(partnerHue(293, 'contrast')).toBe(428)
    expect(partnerHue(260, 'contrast')).toBe(395)
    // Red to blue and orange to violet, never red with green
    expect(partnerHue(25, 'contrast')).toBe(-110)
    expect(partnerHue(55, 'contrast')).toBe(-80)
    expect(partnerHue(350, 'contrast')).toBe(215)
  })

  it('takes a short step for a neighbor, and none for one color alone', () => {
    expect(partnerHue(25, 'analogous')).toBe(75)
    expect(partnerHue(293, 'analogous')).toBe(343)
    expect(partnerHue(293, 'mono')).toBe(293)
  })
})

describe('the gradient of a group', () => {
  it('gives four colors for each theme, from the color to its partner', () => {
    const { dark, light } = backdropStops('#7c3aed', 'contrast')!
    expect(dark).toHaveLength(4)
    expect(light).toHaveLength(4)
    for (const color of [...dark, ...light])
      expect(color).toMatch(/^oklch\([\d.]+ [\d.]+ [\d.]+\)$/)
    // The first two keep the hue of the group, the last two that of its partner
    expect(parts(dark[0])[2]).toBeCloseTo(293, 0)
    expect(parts(dark[1])[2]).toBeCloseTo(293, 0)
    expect(parts(dark[2])[2]).toBeCloseTo(68, 0)
    expect(parts(dark[3])[2]).toBeCloseTo(68, 0)
    expect(parts(light[2])[2]).toBeCloseTo(68, 0)
  })

  it('stays dark under the dark theme and pale under the light one', () => {
    for (const color of ['#7c3aed', '#ef4444', '#f59e0b', '#22c55e', '#fff', '#000']) {
      const { dark, light } = backdropStops(color, 'contrast')!
      // Light text has to be read on the cards over it, dark text on these
      for (const stop of dark) expect(parts(stop)[0], color).toBeLessThanOrEqual(0.75)
      for (const stop of light) expect(parts(stop)[0], color).toBeGreaterThanOrEqual(0.8)
      // From the darkest corner to the lightest
      expect(parts(dark[0])[0]).toBeLessThan(parts(dark[3])[0])
    }
  })

  it('keeps a gray group gray', () => {
    const { dark, light } = backdropStops('#6b7280', 'contrast')!
    for (const stop of [...dark, ...light]) expect(parts(stop)[1]).toBeLessThan(0.04)
    // And a vivid one vivid, within what a page can carry
    const vivid = backdropStops('#ef4444', 'contrast')!
    expect(parts(vivid.dark[2])[1]).toBeGreaterThanOrEqual(0.1)
    expect(parts(vivid.dark[2])[1]).toBeLessThanOrEqual(0.15)
  })

  it('changes with the kind of gradient, and is none when off', () => {
    const hue = (backdrop: 'contrast' | 'analogous' | 'mono') =>
      parts(backdropStops('#3b82f6', backdrop)!.dark[2])[2]
    expect(hue('contrast')).toBeCloseTo(34.8, 0)
    expect(hue('analogous')).toBeCloseTo(309.8, 0)
    expect(hue('mono')).toBeCloseTo(259.8, 0)
    expect(backdropStops('#3b82f6', 'off')).toBeNull()
  })
})

describe('the choice of gradient', () => {
  beforeEach(() => {
    localStorage.clear()
    resetBackdrop()
  })

  it('offers the gradients and none', () => {
    expect(BACKDROPS).toEqual(['contrast', 'analogous', 'mono', 'off'])
  })

  it('is kept in this browser', () => {
    setBackdrop('mono')
    expect(localStorage.getItem('nimbus-group-backdrop')).toBe('mono')
  })
})
