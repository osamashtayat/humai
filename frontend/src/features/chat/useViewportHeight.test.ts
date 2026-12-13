import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { useViewportHeight } from './useViewportHeight'

class FakeViewport extends EventTarget {
  height = 800
  offsetTop = 0
}

const original = Object.getOwnPropertyDescriptor(globalThis, 'visualViewport')
afterEach(() => {
  if (original) Object.defineProperty(globalThis, 'visualViewport', original)
  else Reflect.deleteProperty(globalThis, 'visualViewport')
})

describe('useViewportHeight', () => {
  it('follows the visual viewport as a phone keyboard opens', () => {
    const vv = new FakeViewport()
    Object.defineProperty(globalThis, 'visualViewport', { configurable: true, value: vv })
    const { result } = renderHook(() => useViewportHeight())
    expect(result.current).toEqual({ height: 800, offsetTop: 0 })
    act(() => {
      vv.height = 420
      vv.offsetTop = 120
      vv.dispatchEvent(new Event('resize'))
    })
    expect(result.current).toEqual({ height: 420, offsetTop: 120 })
  })

  it('is undefined without the API', () => {
    Object.defineProperty(globalThis, 'visualViewport', { configurable: true, value: undefined })
    expect(renderHook(() => useViewportHeight()).result.current).toBeUndefined()
  })
})
