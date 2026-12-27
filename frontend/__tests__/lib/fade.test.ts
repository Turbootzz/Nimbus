import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { passClicksThroughFade } from '@/lib/fade'

const root = document.documentElement
const skipTransition = vi.fn(() => setFade(null))
let begin = () => {}
const setFade = (value: unknown) =>
  Object.defineProperty(document, 'activeViewTransition', { value, configurable: true })
// As the browser does: what a listener put off runs before the next event
const send = async (type: string, target: Element, init: MouseEventInit = {}) => {
  target.dispatchEvent(new MouseEvent(type, { bubbles: true, ...init }))
  await Promise.resolve()
}

describe('a click during a fade', () => {
  let stop = () => {}
  let button: HTMLButtonElement
  const got = vi.fn()

  beforeEach(() => {
    vi.clearAllMocks()
    document.body.innerHTML = '<button><i></i></button><button></button>'
    button = document.querySelector('button')!
    document.elementFromPoint = () => button.firstElementChild
    for (const type of ['mousedown', 'click']) button.addEventListener(type, got)
    setFade({ skipTransition, ready: new Promise<void>((resolve) => (begin = resolve)) })
    begin()
    stop = passClicksThroughFade()
  })
  afterEach(() => {
    stop()
    setFade(null)
  })

  it('ends the fade and reaches what is under the pointer, once', async () => {
    const rootGot = vi.fn()
    root.addEventListener('click', rootGot)
    await send('mousedown', root)
    expect(skipTransition).toHaveBeenCalledOnce()
    expect(document.activeElement).toBe(button)
    // The button comes up after the fade: the click still has no element
    await send('click', root, { metaKey: true })
    root.removeEventListener('click', rootGot)

    expect(got.mock.calls.map(([e]) => e.type)).toEqual(['mousedown', 'click'])
    // Still a click that opens a new tab
    expect(got.mock.calls[1][0].metaKey).toBe(true)
    // The one from the browser stops; only the one handed on gets here
    expect(rootGot).toHaveBeenCalledOnce()
    expect(rootGot.mock.calls[0][0].target).toBe(button.firstElementChild)
  })

  it('waits for a fade that has not begun', async () => {
    setFade({ skipTransition, ready: new Promise<void>((resolve) => (begin = resolve)) })
    await send('mousedown', root)
    await send('click', root)
    expect(skipTransition).not.toHaveBeenCalled()
    begin()
    await vi.waitFor(() => expect(got).toHaveBeenCalledTimes(2))
    expect(got.mock.calls.map(([e]) => e.type)).toEqual(['mousedown', 'click'])
  })

  it('reaches what was pressed just before the fade', async () => {
    await send('mousedown', button.firstElementChild!)
    await send('click', root)
    expect(got.mock.calls.map(([e]) => e.type)).toEqual(['mousedown', 'click'])
  })

  it('reaches a button that was pressed on its icon and let go beside it', async () => {
    await send('mousedown', button.firstElementChild!)
    document.elementFromPoint = () => button
    await send('click', root)
    expect(got).toHaveBeenCalledTimes(2)
  })

  it('does nothing when the pointer came up on something else', async () => {
    await send('mousedown', document.querySelectorAll('button')[1])
    await send('click', root)
    expect(got).not.toHaveBeenCalled()
  })

  it('forgets a press once the next one is on nothing', async () => {
    setFade(null)
    await send('mousedown', button)
    document.elementFromPoint = () => root
    await send('mousedown', root)
    document.elementFromPoint = () => button
    await send('click', root)
    expect(got.mock.calls.map(([e]) => e.type)).toEqual(['mousedown'])
  })

  it('leaves other clicks alone', async () => {
    setFade(null)
    await send('mousedown', button)
    await send('click', button)
    expect(got).toHaveBeenCalledTimes(2)
  })
})
