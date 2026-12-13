import { useEffect, useState } from 'react'

/**
 * The visible height when a phone's on-screen keyboard is up (`visualViewport`), so the composer stays above it.
 * Undefined where the API is missing; CSS then falls back to 100dvh.
 */
export function useViewportHeight(): number | undefined {
  const [height, setHeight] = useState(() => globalThis.visualViewport?.height)
  useEffect(() => {
    const vv = globalThis.visualViewport
    if (!vv) return
    const update = () => setHeight(vv.height)
    update()
    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    return () => {
      vv.removeEventListener('resize', update)
      vv.removeEventListener('scroll', update)
    }
  }, [])
  return height
}
