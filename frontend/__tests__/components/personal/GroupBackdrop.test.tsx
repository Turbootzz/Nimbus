import { beforeEach, describe, expect, it } from 'vitest'
import { act, render } from '@testing-library/react'
import GroupBackdrop from '@/components/personal/GroupBackdrop'
import { backdropStops, resetBackdrop, setBackdrop } from '@/lib/group-backdrop'

const root = document.documentElement
const set = (name: string) => root.style.getPropertyValue(name)

beforeEach(() => {
  localStorage.clear()
  resetBackdrop()
})

describe('the backdrop of the open tab', () => {
  it('hands the colors of the gradient to the page, and makes the cards see-through', () => {
    const { unmount } = render(<GroupBackdrop color="#7c3aed" />)
    const stops = backdropStops('#7c3aed', 'contrast')!
    expect(root.getAttribute('data-group-backdrop')).toBe('glass')
    for (const at of [1, 2, 3, 4]) {
      expect(set(`--backdrop-dark-${at}`)).toBe(stops.dark[at - 1])
      expect(set(`--backdrop-light-${at}`)).toBe(stops.light[at - 1])
    }
    // Nothing of it is left on the pages without tabs
    unmount()
    expect(root.hasAttribute('data-group-backdrop')).toBe(false)
    expect(set('--backdrop-dark-1')).toBe('')
    expect(set('--backdrop-light-4')).toBe('')
  })

  it('follows the tab that is open', () => {
    const { rerender } = render(<GroupBackdrop color="#7c3aed" />)
    rerender(<GroupBackdrop color="#ef4444" />)
    expect(set('--backdrop-dark-2')).toBe(backdropStops('#ef4444', 'contrast')!.dark[1])
    expect(root.hasAttribute('data-group-backdrop')).toBe(true)
    // A view without a group on screen has none
    rerender(<GroupBackdrop />)
    expect(root.hasAttribute('data-group-backdrop')).toBe(false)
    expect(set('--backdrop-dark-2')).toBe('')
  })

  it('leaves the glass the user has set as it is', () => {
    render(<GroupBackdrop color="#7c3aed" glass />)
    expect(root.getAttribute('data-group-backdrop')).toBe('')
  })

  it('changes with the choice, and goes when it is none', () => {
    render(<GroupBackdrop color="#3b82f6" />)
    act(() => setBackdrop('mono'))
    expect(set('--backdrop-dark-3')).toBe(backdropStops('#3b82f6', 'mono')!.dark[2])
    act(() => setBackdrop('off'))
    expect(root.hasAttribute('data-group-backdrop')).toBe(false)
    expect(set('--backdrop-dark-3')).toBe('')
  })

  it('reads the choice of this browser', () => {
    localStorage.setItem('nimbus-group-backdrop', 'off')
    render(<GroupBackdrop color="#3b82f6" />)
    expect(root.hasAttribute('data-group-backdrop')).toBe(false)
  })
})
