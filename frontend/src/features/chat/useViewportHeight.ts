import { useEffect, useState } from 'react'

export interface VisibleViewport {
  height: number
  /** How far iOS has scrolled the page under an open keyboard; the chat follows it so its header stays in view. */
  offsetTop: number
}

/**
 * Wait this long after focus leaves an input for iOS Safari's keyboard-dismiss animation to settle, in case WebKit
 * updates `visualViewport.offsetTop` or leaves `window.scrollY` shifted without firing a trailing `visualViewport` event.
 */
export const KEYBOARD_SETTLE_MS = 300

function isEditableFocused(): boolean {
  const el = globalThis.document?.activeElement
  if (!el) return false
  if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) return true
  return el instanceof HTMLElement && el.isContentEditable
}

function layoutHeight(vvHeight: number): number {
  const inner = globalThis.innerHeight
  return typeof inner === 'number' && inner > 0 ? inner : vvHeight
}

function read(): VisibleViewport | undefined {
  const vv = globalThis.visualViewport
  if (!vv) return undefined
  // Clamp against the slack between layout and visual viewports: on iOS Safari, `offsetTop` can stay non-zero after
  // the keyboard closes even once `vv.height` is back to full height, which would push the fixed chat down.
  const maxOffset = Math.max(0, layoutHeight(vv.height) - vv.height)
  const offsetTop = Math.max(0, Math.min(vv.offsetTop, maxOffset))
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
  const [viewport, setViewport] = useState(read)
  useEffect(() => {
    const vv = globalThis.visualViewport
    if (!vv) return

    let rafId: number | null = null
    let settleTimer: ReturnType<typeof setTimeout> | null = null

    const clearPending = () => {
      if (rafId !== null) {
        globalThis.cancelAnimationFrame?.(rafId)
        rafId = null
      }
      if (settleTimer !== null) {
        clearTimeout(settleTimer)
        settleTimer = null
      }
    }

    const sync = () => {
      const next = read()
      setViewport((prev) =>
        prev && next && prev.height === next.height && prev.offsetTop === next.offsetTop ? prev : next,
      )
    }

    const update = () => {
      // When the keyboard is closed and nothing editable is focused, snap any leftover iOS scroll back to the top.
      if (!isEditableFocused() && vv.height >= layoutHeight(vv.height) - 1) {
        resetScrollIfNeeded()
      }
      sync()
    }

    const onFocusOut = () => {
      clearPending()
      const settle = () => {
        if (!isEditableFocused()) resetScrollIfNeeded()
        sync()
      }
      if (typeof globalThis.requestAnimationFrame === 'function') {
        rafId = globalThis.requestAnimationFrame(() => {
          rafId = null
          settle()
        })
      } else {
        settle()
      }
      settleTimer = setTimeout(() => {
        settleTimer = null
        settle()
      }, KEYBOARD_SETTLE_MS)
    }

    // Clear any scroll left over from an earlier screen (e.g. scrolling to the 18+ box on Landing).
    if (!isEditableFocused()) resetScrollIfNeeded()

    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    globalThis.addEventListener('resize', update)
    globalThis.addEventListener('scroll', update)
    globalThis.document?.addEventListener('focusout', onFocusOut)
    return () => {
      clearPending()
      vv.removeEventListener('resize', update)
      vv.removeEventListener('scroll', update)
      globalThis.removeEventListener('resize', update)
      globalThis.removeEventListener('scroll', update)
      globalThis.document?.removeEventListener('focusout', onFocusOut)
    }
  }, [])
  return viewport
}
