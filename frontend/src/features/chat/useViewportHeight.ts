import { useEffect, useState } from 'react'

export interface VisibleViewport {
  height: number
  /** How far iOS has scrolled the page under an open keyboard; the chat follows it so its header stays in view. */
  offsetTop: number
}

/**
 * Wait this long after focus leaves an input for iOS Safari's keyboard-dismiss animation to finish (~300–350 ms),
 * in case WebKit settles `visualViewport.offsetTop` or leaves `window.scrollY` shifted without a trailing event.
 */
export const KEYBOARD_SETTLE_MS = 400

function isEditableFocused(): boolean {
  const el = globalThis.document?.activeElement
  if (!el) return false
  if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) return true
  return el instanceof HTMLElement && el.isContentEditable
}

function isUnzoomed(vv: VisualViewport): boolean {
  return (vv.scale ?? 1) <= 1.01
}

function read(forceTop = false): VisibleViewport | undefined {
  const vv = globalThis.visualViewport
  if (!vv) return undefined
  // Do NOT clamp `offsetTop` against `window.innerHeight - vv.height`: on iOS 26 Safari, `window.innerHeight` shrinks
  // to match `vv.height` while `vv.offsetTop` is still ~340 px, so that clamp would force `top: 0` and push the chat
  // off the top of the screen while the keyboard is up.
  const offsetTop = forceTop && isUnzoomed(vv) ? 0 : Math.max(0, vv.offsetTop)
  return { height: vv.height, offsetTop }
}

function resetScrollIfNeeded(): void {
  const vv = globalThis.visualViewport
  const scrolled =
    (globalThis.scrollY ?? 0) !== 0 ||
    (globalThis.scrollX ?? 0) !== 0 ||
    (vv != null && (vv.offsetTop !== 0 || (vv.pageTop ?? 0) !== 0))
  if (scrolled) globalThis.scrollTo?.(0, 0)
}

/**
 * The visible part of the page when a phone's on-screen keyboard is up (`visualViewport`), so the composer stays above
 * the keyboard. Resets page scroll when the keyboard closes so iOS Safari does not leave the chat shifted off-top.
 * Undefined where the API is missing; CSS then falls back to 100dvh.
 */
export function useViewportHeight(): VisibleViewport | undefined {
  const [viewport, setViewport] = useState(() => read(!isEditableFocused()))
  useEffect(() => {
    const vv = globalThis.visualViewport
    if (!vv) return

    // Track the tallest visual viewport height seen at the current width so we can tell when the keyboard has returned
    // to full height even on iOS 26 where `window.innerHeight` shrinks alongside `vv.height`.
    let lastWidth = vv.width
    let closedHeight = vv.height
    let settleTimer: ReturnType<typeof setTimeout> | null = null

    const clearPending = () => {
      if (settleTimer !== null) {
        clearTimeout(settleTimer)
        settleTimer = null
      }
    }

    const sync = (forceTop = false) => {
      const next = read(forceTop)
      setViewport((prev) =>
        prev && next && prev.height === next.height && prev.offsetTop === next.offsetTop ? prev : next,
      )
    }

    const update = () => {
      if (vv.width !== lastWidth) {
        lastWidth = vv.width
        closedHeight = vv.height
      } else if (vv.height > closedHeight) {
        closedHeight = vv.height
      }
      // Only snap back to top when nothing editable is focused AND the keyboard has returned to full height.
      const keyboardClosed = !isEditableFocused() && vv.height >= closedHeight - 2
      if (keyboardClosed) resetScrollIfNeeded()
      sync(keyboardClosed)
    }

    const onFocusIn = () => {
      if (isEditableFocused()) clearPending()
    }

    const onFocusOut = () => {
      clearPending()
      // Wait for iOS's keyboard-hide animation to finish before forcing scroll back to top; clamping mid-animation can
      // flash the chat off-screen or be undone by WebKit.
      settleTimer = setTimeout(() => {
        settleTimer = null
        if (!isEditableFocused()) {
          resetScrollIfNeeded()
          sync(true)
        }
      }, KEYBOARD_SETTLE_MS)
    }

    // Clear any scroll left over from an earlier screen (e.g. scrolling to the 18+ box on Landing).
    if (!isEditableFocused()) resetScrollIfNeeded()

    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    globalThis.addEventListener('resize', update)
    globalThis.addEventListener('scroll', update)
    globalThis.document?.addEventListener('focusin', onFocusIn)
    globalThis.document?.addEventListener('focusout', onFocusOut)
    return () => {
      clearPending()
      vv.removeEventListener('resize', update)
      vv.removeEventListener('scroll', update)
      globalThis.removeEventListener('resize', update)
      globalThis.removeEventListener('scroll', update)
      globalThis.document?.removeEventListener('focusin', onFocusIn)
      globalThis.document?.removeEventListener('focusout', onFocusOut)
    }
  }, [])
  return viewport
}
