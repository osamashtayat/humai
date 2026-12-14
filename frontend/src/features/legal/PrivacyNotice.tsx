import type { ReactNode } from 'react'
import { Blank, Email } from './Blank'

interface Row {
  what: ReactNode
  why: string
  basis: string
  howLong: ReactNode
}

// The table in docs/legal/privacy.md, as one block per row so it reads on a phone.
const rows: Row[] = [
  {
    what: 'Your chat messages',
    why: 'To deliver them to your partner (human rounds) or to the AI (AI rounds).',
    basis: 'Performing our agreement with you (Art. 6(1)(b)).',
    howLong:
      'In server memory only, for the round. In human rounds the last 40 messages are held in memory until 60 seconds after the round ends, only so the chat can be reported, then dropped. Never written to disk or logs unless reported.',
  },
  {
    what: 'Messages sent to an AI provider (AI rounds only)',
    why: "To generate the AI partner's replies.",
    basis: 'Art. 6(1)(b).',
    howLong: 'See “AI providers” below.',
  },
  {
    what: "Reported chats: both sides' messages, times relative to the round start, whether the partner was human or AI (and which AI model and persona), the report reason, and a salted hash of the reported player's IP address",
    why: 'To review abuse and illegal content, and to extend blocks.',
    basis:
      'Our legitimate interest in keeping players safe (Art. 6(1)(f)), and legal obligations where they apply (Art. 6(1)(c)).',
    howLong: (
      <>
        Encrypted with a key that is not stored on the game server. Deleted automatically after{' '}
        <strong>14 days</strong>. Encrypted backup copies are deleted within 7 more days.
      </>
    ),
  },
  {
    what: 'Your IP address',
    why: 'To connect you, stop you matching with yourself, and enforce rate limits and blocks.',
    basis: 'Legitimate interest in running the game securely (Art. 6(1)(f)).',
    howLong: (
      <>
        Our game server turns it into a salted hash held <strong>in memory only</strong>. Blocks normally last 24 hours.
        The raw address is not stored: our server and hosting logs keep no IP addresses. Our CDN provider, Cloudflare,
        sees it to deliver the site and tells our server your country, so we can block the countries in our{' '}
        <a href="/terms">Terms</a>. We have turned off Cloudflare's request logging.
      </>
    ),
  },
  {
    what: 'Anonymous game statistics: the hour of the round, whether the partner was human or AI, your guess, whether it was right, round length, number of messages, how the round ended, the AI model and prompt version',
    why: 'To show public stats and improve the game.',
    basis: 'Legitimate interest (Art. 6(1)(f)).',
    howLong: "Kept indefinitely. It contains no message text, no IP and no identifier, and isn't linked to reports.",
  },
  {
    what: "A temporary reconnect code in your browser's session storage",
    why: 'To let you rejoin a round if your connection drops.',
    basis: 'Art. 6(1)(b).',
    howLong: 'Deleted when you close the tab.',
  },
  {
    what: 'Server metrics (counts such as “rounds per minute”)',
    why: 'To keep the service running.',
    basis: 'Legitimate interest (Art. 6(1)(f)).',
    howLong: 'Counts only, nothing about individual players.',
  },
  {
    what: 'Error reports when something breaks: what went wrong and where in our code, the page address without anything after “?”, your browser and operating system type, and how long the page took to load',
    why: 'To find and fix bugs.',
    basis: 'Legitimate interest (Art. 6(1)(f)).',
    howLong: 'Kept by our error-tracking provider, Sentry, for up to 90 days. They contain no chat messages, no IP address and no identifier: your browser sends them to our own server, which removes anything that could identify you before passing them on.',
  },
]

/** Text from docs/legal/privacy.md (P-02). Keep the two in step: change the doc first, then this page. */
export function PrivacyNotice() {
  return (
    <>
      <p className="legal-meta">
        Effective date: <Blank>effective date</Blank>
      </p>

      <h2>The short version</h2>
      <ul>
        <li>We don't have accounts, and we don't ask for your name, email or age (beyond a tick box).</li>
        <li>
          <strong>We don't keep your chats.</strong> Messages pass through our server's memory and are gone when the
          round ends.
        </li>
        <li>
          <strong>The one exception is a report.</strong> If anyone reports a chat, that chat is stored{' '}
          <strong>encrypted for 14 days</strong> so a person can review it, then deleted.
        </li>
        <li>
          <strong>When your partner is an AI, your messages are sent to an AI provider</strong> to generate its replies
          (details below).
        </li>
        <li>
          <strong>We don't store your IP address</strong>, and our hosting logs don't keep it. We turn it into a
          scrambled code (a salted hash) that is kept in memory only, to stop people matching with themselves and to
          enforce limits and blocks.
        </li>
        <li>
          We keep anonymous game statistics (for example “guessed right, partner was AI”) that can't be linked to you.
        </li>
        <li>No cookies, no ads, no trackers.</li>
      </ul>

      <h2>Who we are</h2>
      <p>
        Osama, <Blank>postal address</Blank>, is responsible for your data (the “controller”). Contact: <Email />. Our
        representative in the EU under GDPR Art. 27: <Blank>EU representative</Blank>.
      </p>

      <h2>What we handle, why, and for how long</h2>
      {rows.map((row, i) => (
        <section key={i}>
          <h3>{row.what}</h3>
          <p>
            <strong>Why:</strong> {row.why} <strong>Legal basis (GDPR / UK GDPR):</strong> {row.basis}{' '}
            <strong>How long:</strong> {row.howLong}
          </p>
        </section>
      ))}
      <p>
        Chats can contain anything a player types, including sensitive information. Please don't share personal details
        in the game; the rules forbid it.
      </p>

      <h2>AI providers</h2>
      <p>
        When your partner is an AI, the messages of that round (yours and the AI's) are sent to an AI provider so it can
        write the next reply. We send only the conversation text and instructions for the AI's character. We don't send
        your IP address or any identifier of you.
      </p>
      <p>We only use AI providers and routes that:</p>
      <ul>
        <li>don't use your messages to train their models;</li>
        <li>
          either don't store the messages at all (they are processed in memory and discarded), or delete them within 30
          days, except where the provider's safety systems flag a conversation for abuse review;
        </li>
        <li>are bound by data processing terms with us.</li>
      </ul>
      <p>
        Our AI providers are currently based in the USA. They can change as we test models. The current list, with each
        provider's retention, is available on request at <Email />.
      </p>

      <h2>Sharing</h2>
      <p>We don't sell or share your data for advertising. We share it only with:</p>
      <ul>
        <li>AI providers, in AI rounds (see above);</li>
        <li>
          our hosting provider <Blank>hosting provider and country</Blank>, which runs our server, and our backup
          storage provider <Blank>backup provider</Blank>, which only holds encrypted copies;
        </li>
        <li>our CDN provider, Cloudflare, which delivers the site and sees your IP address to do so;</li>
        <li>
          our error-tracking provider, Sentry (Functional Software, Inc.), which stores error reports in the EU (Germany)
          and never receives your IP address or chat messages;
        </li>
        <li>
          <Blank>who reviews reports</Blank>, who can decrypt and read reported chats;
        </li>
        <li>
          the police or other authorities, when the law requires it or when a reported chat shows a serious risk to
          someone's safety or a serious crime (for example child sexual abuse material).
        </li>
      </ul>

      <h2>International transfers</h2>
      <p>
        Our AI providers are currently in the USA. When we send them messages we rely on{' '}
        <Blank>transfer mechanism, e.g. Standard Contractual Clauses</Blank> and the UK equivalents.
      </p>

      <h2>Your rights</h2>
      <p>
        You have rights to access, correct, delete or restrict your data, to object to processing based on legitimate
        interests, and to complain to a data protection authority (in the UK, the Information Commissioner's Office,
        ico.org.uk; in the EU, your national authority).
      </p>
      <p>
        Because we don't keep accounts, names or IP addresses, we usually can't tell which data is yours. If you want to
        use a right for a reported chat, email <Email /> with the approximate time of the round and what was said, and
        we will do our best within 14 days of the report, after which it is deleted anyway.
      </p>

      <h2>Age</h2>
      <p>
        HUMAI is for people aged 18 and over. We don't knowingly handle data of anyone under 18. If you believe a child
        is using the game, email <Email />.
      </p>

      <h2>Changes</h2>
      <p>
        We will update this notice when what we do changes, for example when we add or change an AI provider. The date
        at the top shows the latest version.
      </p>
    </>
  )
}
