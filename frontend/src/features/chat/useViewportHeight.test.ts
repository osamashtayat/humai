import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { KEYBOARD_SETTLE_MS, useViewportHeight } from './useViewportHeight'

class FakeViewport extends EventTarget {
  width = 390
  height = 800
  offsetTop = 0
  pageTop = 0
  scale = 1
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

  it('preserves offsetTop on iOS 26 Safari when window.innerHeight shrinks to match visualViewport.height', () => {
    const vv = new FakeViewport()
    vv.height = 714
    const scrollTo = vi.fn()
    Object.defineProperty(globalThis, 'innerHeight', { configurable: true, value: 714 })
    Object.defineProperty(globalThis, 'scrollTo', { configurable: true, value: scrollTo })
    Object.defineProperty(globalThis, 'visualViewport', { configurable: true, value: vv })

    const input = document.createElement('input')
    document.body.appendChild(input)

    try {
      const { result } = renderHook(() => useViewportHeight())
      expect(result.current).toEqual({ height: 714, offsetTop: 0 })

      // On iOS 26 Safari, opening the keyboard shrinks both window.innerHeight and visualViewport.height to 377
      // while panning visualViewport.offsetTop to 337.
      act(() => {
        input.focus()
        document.dispatchEvent(new FocusEvent('focusin', { bubbles: true }))
        vv.height = 377
        vv.offsetTop = 337
        vv.pageTop = 337
        Object.defineProperty(globalThis, 'innerHeight', { configurable: true, value: 377 })
        vv.dispatchEvent(new Event('resize'))
      })
      expect(result.current).toEqual({ height: 377, offsetTop: 337 })
      expect(scrollTo).not.toHaveBeenCalled()
    } finally {
      input.remove()
    }
  })

  it('snaps stale offsetTop to 0 and resets window scroll when the keyboard closes', () => {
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

  it('resets scroll and stale offsetTop after focus leaves an input even without a trailing visualViewport event', () => {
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
      const { result } = renderHook(() => useViewportHeight())
      expect(scrollTo).not.toHaveBeenCalled()

      act(() => {
        vv.height = 760
        vv.offsetTop = 24
        input.blur()
        document.dispatchEvent(new FocusEvent('focusout', { bubbles: true }))
        vi.advanceTimersByTime(KEYBOARD_SETTLE_MS)
      })
      expect(scrollTo).toHaveBeenCalledWith(0, 0)
      expect(result.current).toEqual({ height: 760, offsetTop: 0 })
    } finally {
      input.remove()
    }
  })

  it('is undefined without the API', () => {
    Object.defineProperty(globalThis, 'visualViewport', { configurable: true, value: undefined })
    expect(renderHook(() => useViewportHeight()).result.current).toBeUndefined()
  })
})
