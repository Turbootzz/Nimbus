const FOCUSABLE = 'a[href], button, input, select, textarea, [tabindex]'

/**
 * While one page fades into another the browser shows a picture of it, and
 * every press and click lands on <html>. This ends the fade and hands them to
 * what is under the pointer, so quick clicks are not lost. Returns its cleanup.
 *
 * ponytail: browsers with view transitions but without activeViewTransition
 * (before Chrome 142, Safari 26.2, Firefox 147) lose a click made in those
 * 180 ms; have the layout keep the transition itself if that ever matters.
 */
export function passClicksThroughFade(): () => void {
  const root = document.documentElement
  let pressed: EventTarget | null = null

  const handOn = (event: MouseEvent) => {
    const target = document.elementFromPoint(event.clientX, event.clientY)
    if (!target || target === root) return
    // A press during the fade often ends after it, and then the click has no
    // element of its own either. It counts for what was pressed only.
    if (event.type === 'click' && target !== pressed) return
    if (event.type === 'mousedown') target.closest<HTMLElement>(FOCUSABLE)?.focus()
    target.dispatchEvent(new MouseEvent(event.type, event))
  }

  const pass = (event: MouseEvent) => {
    if (event.target !== root) {
      // Also what is handed on: it comes past here again
      if (event.type === 'mousedown') pressed = event.target
      return
    }
    event.stopPropagation()
    const fade = document.activeViewTransition
    if (!fade) return handOn(event)
    // React reports a fade that ends before it began as an error
    const end = () => {
      fade.skipTransition()
      handOn(event)
    }
    fade.ready.then(end, end)
  }

  window.addEventListener('mousedown', pass, true)
  window.addEventListener('click', pass, true)
  return () => {
    window.removeEventListener('mousedown', pass, true)
    window.removeEventListener('click', pass, true)
  }
}
