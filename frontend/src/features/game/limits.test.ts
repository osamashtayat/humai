import { describe, expect, it } from 'vitest'
import { checkText, hasNonLatinLetters } from './limits'

describe('English-only script check (BE-21)', () => {
  it.each(['مرحبا', 'hi привет', 'hеllo', 'ok 你好', 'γεια', 'שלום', 'こんにちは', '안녕', 'नमस्ते'])(
    'refuses %s',
    (text) => {
      expect(hasNonLatinLetters(text)).toBe(true)
      expect(checkText(text, 'c1')).toBe('not_english')
    },
  )

  it.each(['hey whats up', 'café naïve Ångström', '¿qué tal? señor', 'ana mn wen', '2+2=4?! $5 <3 :) ♥ ©', '👋🏽😂🇯🇴', 'é'])(
    'allows %s',
    (text) => {
      expect(hasNonLatinLetters(text)).toBe(false)
      expect(checkText(text, 'c1')).toBeNull()
    },
  )
})
