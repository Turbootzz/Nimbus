// What a press or click on `element` is for: the button around an icon
const control = (element: Element): Element =>
  element.closest('a[href], button, input, select, textarea, [tabindex]') ?? element

/**
 * While one page fades into another the browser shows a picture of it, and
 * every press and click lands on <html>. This ends the fade and hands them to
 * what is under the pointer, so quick clicks are not lost. Returns its cleanup.
 *
 * ponytail: a middle click in those 180 ms opens no tab, since only the browser
 * itself can do that. Browsers with view transitions but without activeViewTransition
 * (before Chrome 142, Safari 26.2, Firefox 147) lose every click then; have the layout keep the transition itself if that ever matters.
 */
export function passClicksThroughFade(): () => void {
  const root = document.documentElement
  let pressed: Element | null = null

  const handOn = (event: MouseEvent) => {
    // A new press, maybe on nothing: the one before it no longer counts
    if (event.type === 'mousedown') pressed = null
    const target = document.elementFromPoint(event.clientX, event.clientY)
    if (!target || target === root) return
    // A press during the fade often ends after it, and then the click has no
    // element of its own either. It counts for what was pressed only.
    if (event.type === 'click' && !(pressed && control(target) === control(pressed))) return
    const focusable = control(target)
    if (event.type === 'mousedown' && focusable instanceof HTMLElement) focusable.focus()
    target.dispatchEvent(new MouseEvent(event.type, event))
  }

  const pass = (event: MouseEvent) => {
    if (event.target !== root) {
      // Also what is handed on: it comes past here again
      if (event.type === 'mousedown') pressed = event.target as Element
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
