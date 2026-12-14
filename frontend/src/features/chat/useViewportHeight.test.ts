import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { KEYBOARD_SETTLE_MS, useViewportHeight } from './useViewportHeight'

class FakeViewport extends EventTarget {
  height = 800
  offsetTop = 0
  pageTop = 0
}

const originalVV = Object.getOwnPropertyDescriptor(globalThis, 'visualViewport')
const originalInnerHeight = Object.getOwnPropertyDescriptor(globalThis, 'innerHeight')
const originalScrollY = Object.getOwnPropertyDescriptor(globalThis, 'scrollY')
const originalScrollTo = Object.getOwnPropertyDescriptor(globalThis, 'scrollTo')

function restore(prop: string, desc: PropertyDescriptor | undefined) {
  if (desc) Object.defineProperty(globalThis, prop, desc)
  else Reflect.deleteProperty(globalThis, prop)
}

afterEach(() => {
  vi.useRealTimers()
  restore('visualViewport', originalVV)
  restore('innerHeight', originalInnerHeight)
  restore('scrollY', originalScrollY)
  restore('scrollTo', originalScrollTo)
})

describe('useViewportHeight', () => {
  it('follows the visual viewport as a phone keyboard opens', () => {
    const vv = new FakeViewport()
    Object.defineProperty(globalThis, 'innerHeight', { configurable: true, value: 800 })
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

  it('clamps stale offsetTop and resets window scroll when the keyboard closes', () => {
    const vv = new FakeViewport()
    const scrollTo = vi.fn(() => {
      Object.defineProperty(globalThis, 'scrollY', { configurable: true, value: 0 })
      vv.offsetTop = 0
      vv.pageTop = 0
    })
    Object.defineProperty(globalThis, 'innerHeight', { configurable: true, value: 800 })
    Object.defineProperty(globalThis, 'scrollY', { configurable: true, value: 0 })
    Object.defineProperty(globalThis, 'scrollTo', { configurable: true, value: scrollTo })
    Object.defineProperty(globalThis, 'visualViewport', { configurable: true, value: vv })

    const { result } = renderHook(() => useViewportHeight())
    act(() => {
      vv.height = 460
      vv.offsetTop = 260
      vv.pageTop = 260
      Object.defineProperty(globalThis, 'scrollY', { configurable: true, value: 260 })
      vv.dispatchEvent(new Event('resize'))
    })
    expect(result.current).toEqual({ height: 460, offsetTop: 260 })

    // Keyboard closes: iOS Safari can report full height while offsetTop / scrollY are still stuck non-zero.
    act(() => {
      vv.height = 800
      vv.dispatchEvent(new Event('resize'))
    })
    expect(scrollTo).toHaveBeenCalledWith(0, 0)
    expect(result.current).toEqual({ height: 800, offsetTop: 0 })
  })

  it('resets scroll after focus leaves an input even without a trailing visualViewport event', () => {
    vi.useFakeTimers()
    const vv = new FakeViewport()
    const scrollTo = vi.fn()
    Object.defineProperty(globalThis, 'innerHeight', { configurable: true, value: 800 })
    Object.defineProperty(globalThis, 'scrollY', { configurable: true, value: 180 })
    Object.defineProperty(globalThis, 'scrollTo', { configurable: true, value: scrollTo })
    Object.defineProperty(globalThis, 'visualViewport', { configurable: true, value: vv })

    const input = document.createElement('input')
    document.body.appendChild(input)
    input.focus()

    try {
      renderHook(() => useViewportHeight())
      expect(scrollTo).not.toHaveBeenCalled()

      act(() => {
        vv.height = 800
        vv.offsetTop = 180
        input.blur()
        document.dispatchEvent(new FocusEvent('focusout', { bubbles: true }))
        vi.advanceTimersByTime(KEYBOARD_SETTLE_MS)
      })
      expect(scrollTo).toHaveBeenCalledWith(0, 0)
    } finally {
      input.remove()
    }
  })

  it('is undefined without the API', () => {
    Object.defineProperty(globalThis, 'visualViewport', { configurable: true, value: undefined })
    expect(renderHook(() => useViewportHeight()).result.current).toBeUndefined()
  })
})
