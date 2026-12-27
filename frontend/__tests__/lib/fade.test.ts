import { afterEach, describe, expect, it, vi } from 'vitest'
import { passClicksThroughFade } from '@/lib/fade'

const root = document.documentElement
const setFade = (value: unknown) =>
  Object.defineProperty(document, 'activeViewTransition', { value, configurable: true })

describe('a click during a fade', () => {
  let stop = () => {}
  const setup = () => {
    document.body.innerHTML = '<button>Lab</button>'
    const button = document.querySelector('button')!
    const clicked = vi.fn()
    button.addEventListener('click', clicked)
    document.elementFromPoint = () => button
    stop = passClicksThroughFade()
    return clicked
  }
  afterEach(() => {
    stop()
    setFade(null)
  })

  it('ends the fade and reaches what is under the pointer, once', () => {
    const clicked = setup()
    const skipTransition = vi.fn()
    setFade({ skipTransition })
    root.dispatchEvent(new MouseEvent('click', { bubbles: true, metaKey: true }))
    expect(skipTransition).toHaveBeenCalledOnce()
    expect(clicked).toHaveBeenCalledOnce()
    // Still a click that opens a new tab
    expect(clicked.mock.calls[0][0].metaKey).toBe(true)
  })

  it('is left alone without a fade', () => {
    const clicked = setup()
    root.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    expect(clicked).not.toHaveBeenCalled()
  })
})
