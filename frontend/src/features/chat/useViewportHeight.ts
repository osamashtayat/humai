import { useEffect, useState } from 'react'

export interface VisibleViewport {
  height: number
  /** How far iOS has scrolled the page under an open keyboard; the chat follows it so its header stays in view. */
  offsetTop: number
}

function read(): VisibleViewport | undefined {
  const vv = globalThis.visualViewport
  return vv ? { height: vv.height, offsetTop: vv.offsetTop } : undefined
}

/**
 * The visible part of the page when a phone's on-screen keyboard is up (`visualViewport`), so the composer stays above
 * the keyboard. Undefined where the API is missing; CSS then falls back to 100dvh.
 */
export function useViewportHeight(): VisibleViewport | undefined {
  const [viewport, setViewport] = useState(read)
  useEffect(() => {
    const vv = globalThis.visualViewport
    if (!vv) return
    const update = () => setViewport(read())
    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    return () => {
      vv.removeEventListener('resize', update)
      vv.removeEventListener('scroll', update)
    }
  }, [])
  return viewport
}
