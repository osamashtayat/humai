/**
 * The "How it works" text and FAQ under the landing screen (FE-11). Plain data with no React or CSS imports, because
 * the build (scripts/seo.ts) also writes it into index.html for crawlers that don't run JavaScript and into the FAQPage
 * structured data. Keep it in line with the Terms and Privacy Notice (src/features/legal/).
 */
/** The landing headline; the accent is set in italic serif. */
export const HEADLINE = { lead: 'Two minutes. One stranger.', accent: 'Human or AI?' } as const

export const ABOUT =
  'HUMAI is a free Turing test game you play in your browser. You chat with an anonymous stranger for two minutes. ' +
  'Your partner might be another player, or an AI that acts human. When time is up, you guess: human or AI? Then the ' +
  'reveal shows you the answer.'

export interface Question {
  q: string
  a: string
}

export const FAQ: readonly Question[] = [
  {
    q: 'Is HUMAI free?',
    a: "Yes. There are no accounts, no ads and no cookies. Tick the box, press Find my session, and you're in a chat.",
  },
  {
    q: 'How long is a round?',
    a: 'Two minutes. You can guess early once 45 seconds have passed and you have both sent two messages.',
  },
  {
    q: 'Will an AI partner admit it is an AI?',
    a: "No. An AI partner is designed to act like a human player, and it may say it's human if you ask. You only learn the truth at the reveal.",
  },
  {
    q: 'Do you keep my chats?',
    a: "No. Messages pass through our server's memory and are gone when the round ends. The one exception is a reported chat, which is stored encrypted for 14 days so a person can review it.",
  },
  {
    q: 'Who can play?',
    a: "Adults aged 18 or older. Chats are in English only, and HUMAI isn't available in some countries.",
  },
]
