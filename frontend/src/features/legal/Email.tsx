const CONTACT_EMAIL = 'lohengram23@gmail.com'

/** The operator's contact address (docs/legal/), as a mail link. */
export function Email() {
  return <a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>
}
