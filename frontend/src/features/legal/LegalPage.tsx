import { useEffect } from 'react'
import { Wordmark } from '../../shared/ui/Wordmark'
import { PrivacyNotice } from './PrivacyNotice'
import { TermsOfUse } from './TermsOfUse'
import './legal.css'

export type LegalDoc = 'terms' | 'privacy'

const titles: Record<LegalDoc, string> = { terms: 'Terms of Use', privacy: 'Privacy Notice' }

/** FE-07: the texts from P-02 (docs/legal/), as plain pages at /terms and /privacy. */
export function LegalPage({ doc }: { doc: LegalDoc }) {
  useEffect(() => {
    document.title = `${titles[doc]} · HUMAI`
  }, [doc])

  return (
    <main className="screen legal-page">
      <header className="legal-header">
        <a href="/" aria-label="HUMAI, back to the game">
          <Wordmark />
        </a>
        <nav className="small" aria-label="Legal">
          {doc === 'terms' ? <a href="/privacy">Privacy</a> : <a href="/terms">Terms</a>}
        </nav>
      </header>
      <article className="legal-text">
        <h1 className="screen-title">{titles[doc]}</h1>
        {doc === 'terms' ? <TermsOfUse /> : <PrivacyNotice />}
      </article>
      <a className="small legal-back" href="/">
        Back to the game
      </a>
    </main>
  )
}
