/**
 * While one page fades into another the browser shows a picture of it, and
 * every click lands on <html>. This ends the fade and hands the click to what
 * is under the pointer, so quick clicks are not lost. Returns its cleanup.
 */
export function passClicksThroughFade(): () => void {
  const onClick = (event: MouseEvent) => {
    const root = document.documentElement
    if (event.target !== root || !document.activeViewTransition) return
    document.activeViewTransition.skipTransition()
    const target = document.elementFromPoint(event.clientX, event.clientY)
    if (!target || target === root) return
    event.stopPropagation()
    target.dispatchEvent(new MouseEvent('click', event))
  }
  window.addEventListener('click', onClick, true)
  return () => window.removeEventListener('click', onClick, true)
}
