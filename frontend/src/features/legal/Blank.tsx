import type { ReactNode } from 'react'

/** A detail the owner hasn't filled in yet (docs/legal/README.md). Shown on purpose, so it can't ship unnoticed. */
export function Blank({ children }: { children: ReactNode }) {
  return <mark className="legal-blank">[to be filled: {children}]</mark>
}

const CONTACT_EMAIL = 'lohengram23@gmail.com'

export function Email() {
  return <a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>
}
