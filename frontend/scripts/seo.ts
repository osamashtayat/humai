// Search and sharing metadata (FE-11). The SPA has one index.html, so this plugin writes what crawlers read:
//   - each page's <head>: title, description, canonical URL, Open Graph and Twitter card tags, icons;
//   - each page's static body inside #root: the landing text and FAQ, so crawlers that don't run JavaScript (most AI
//     search bots) still see what HUMAI is. React replaces it when it mounts;
//   - JSON-LD structured data on the home page (WebSite, WebApplication, FAQPage);
//   - terms.html and privacy.html (Caddy serves /terms from terms.html), robots.txt and sitemap.xml.
// The landing text comes from src/features/landing/about.ts, the same data the Landing component renders.
import { readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import type { Plugin } from 'vite'
import { ABOUT, FAQ, HEADLINE } from '../src/features/landing/about.ts'
import { DISCLOSURE } from '../src/shared/ui/disclosure.ts'

/** The public origin. scripts/check-dist.mjs allows exactly this origin in the build. */
export const SITE_URL = 'https://playhumai.com'

export interface Page {
  /** URL path, and the file in dist/ that serves it. */
  path: string
  file: string
  title: string
  description: string
}

export const HOME: Page = {
  path: '/',
  file: 'index.html',
  title: 'HUMAI: Human or AI? A two-minute Turing test chat game',
  description:
    'Chat with a stranger for two minutes, then guess: human or AI? A free, anonymous Turing test game in your browser. No sign-up.',
}

export const PAGES: readonly Page[] = [
  HOME,
  {
    path: '/terms',
    file: 'terms.html',
    title: 'Terms of Use · HUMAI',
    description: 'The rules for playing HUMAI, the two-minute human-or-AI chat game.',
  },
  {
    path: '/privacy',
    file: 'privacy.html',
    title: 'Privacy Notice · HUMAI',
    description: "What HUMAI keeps and what it doesn't: no accounts, no cookies, and chats gone when the round ends.",
  },
]

const HEAD = '<!--seo-head-->'
const BODY = '<!--seo-body-->'

// The Wordmark component's markup (src/shared/ui/Wordmark.tsx), so the static page looks the same before React mounts.
const WORDMARK =
  '<p class="wordmark"><span aria-hidden="true">HUM<em class="wordmark-slash">/</em>AI</span>' +
  '<span class="visually-hidden">HUMAI</span></p>'

const SHARE_IMAGE = { path: '/og.png', width: 1200, height: 630, alt: 'HUMAI. Two minutes. One stranger. Human or AI?' }

export function seo(): Plugin {
  let outDir = 'dist'
  return {
    name: 'humai-seo',
    configResolved(config) {
      outDir = path.resolve(config.root, config.build.outDir)
    },
    // Dev server: fill in the home page. The build fills every page in writeBundle, from the finished index.html.
    transformIndexHtml(html, ctx) {
      return ctx.server ? renderPage(html, HOME) : html
    },
    async writeBundle() {
      const template = await readFile(path.join(outDir, 'index.html'), 'utf8')
      await Promise.all([
        ...PAGES.map((page) => writeFile(path.join(outDir, page.file), renderPage(template, page))),
        writeFile(path.join(outDir, 'robots.txt'), robotsTxt()),
        writeFile(path.join(outDir, 'sitemap.xml'), sitemapXml()),
      ])
    },
  }
}

/** Fills index.html's two placeholders for one page. */
export function renderPage(template: string, page: Page): string {
  if (!template.includes(HEAD) || !template.includes(BODY)) {
    throw new Error(`index.html must contain ${HEAD} and ${BODY}`)
  }
  return template.replace(HEAD, headTags(page)).replace(BODY, page.path === '/' ? homeBody() : legalBody(page))
}

function url(pagePath: string): string {
  return pagePath === '/' ? `${SITE_URL}/` : SITE_URL + pagePath
}

function headTags(page: Page): string {
  const tags = [
    `<title>${esc(page.title)}</title>`,
    `<meta name="description" content="${esc(page.description)}" />`,
    `<link rel="canonical" href="${url(page.path)}" />`,
    `<meta property="og:type" content="website" />`,
    `<meta property="og:site_name" content="HUMAI" />`,
    `<meta property="og:locale" content="en_US" />`,
    `<meta property="og:title" content="${esc(page.title)}" />`,
    `<meta property="og:description" content="${esc(page.description)}" />`,
    `<meta property="og:url" content="${url(page.path)}" />`,
    `<meta property="og:image" content="${SITE_URL}${SHARE_IMAGE.path}" />`,
    `<meta property="og:image:width" content="${SHARE_IMAGE.width}" />`,
    `<meta property="og:image:height" content="${SHARE_IMAGE.height}" />`,
    `<meta property="og:image:alt" content="${esc(SHARE_IMAGE.alt)}" />`,
    `<meta name="twitter:card" content="summary_large_image" />`,
    `<link rel="icon" href="/favicon.svg" type="image/svg+xml" />`,
    `<link rel="icon" href="/favicon-48.png" sizes="48x48" type="image/png" />`,
    `<link rel="apple-touch-icon" href="/apple-touch-icon.png" />`,
    `<meta name="theme-color" content="#f2f0eb" />`,
  ]
  if (page.path === '/') tags.push(jsonLd())
  return tags.join('\n    ')
}

/** The landing screen and FAQ as static HTML, in the classes the Landing component uses. */
function homeBody(): string {
  const faq = FAQ.map(({ q, a }) => `<div><h3>${esc(q)}</h3><p>${esc(a)}</p></div>`).join('')
  return (
    '<main class="landing-page"><div class="screen landing">' +
    `<header>${WORDMARK}</header>` +
    `<h1 class="headline">${esc(HEADLINE.lead)} <em>${esc(HEADLINE.accent)}</em></h1>` +
    `<p class="disclosure">${esc(DISCLOSURE)}</p>` +
    '<div class="screen-footer"><noscript><p>HUMAI needs JavaScript to play.</p></noscript>' +
    '<nav class="legal small" aria-label="Legal"><a href="/terms">Terms</a><a href="/privacy">Privacy</a></nav>' +
    '</div></div>' +
    `<section class="about"><h2>How it works</h2><p>${esc(ABOUT)}</p><h2>Questions</h2>${faq}</section>` +
    '</main>'
  )
}

function legalBody(page: Page): string {
  const heading = page.title.replace(/ · HUMAI$/, '')
  return (
    `<main class="screen legal-page"><header class="legal-header"><a href="/">${WORDMARK}</a></header>` +
    `<article class="legal-text"><h1 class="screen-title">${esc(heading)}</h1></article></main>`
  )
}

/** Structured data for the home page. Google doesn't give games software-app rich results, so this is for understanding. */
export function structuredData(): object {
  return {
    '@context': 'https://schema.org',
    '@graph': [
      { '@type': 'WebSite', '@id': `${SITE_URL}/#website`, name: 'HUMAI', url: `${SITE_URL}/`, inLanguage: 'en' },
      {
        '@type': 'WebApplication',
        name: 'HUMAI',
        url: `${SITE_URL}/`,
        description: HOME.description,
        applicationCategory: 'GameApplication',
        operatingSystem: 'Any',
        browserRequirements: 'Requires JavaScript',
        inLanguage: 'en',
        isAccessibleForFree: true,
        offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD' },
        image: SITE_URL + SHARE_IMAGE.path,
      },
      {
        '@type': 'FAQPage',
        mainEntity: FAQ.map(({ q, a }) => ({
          '@type': 'Question',
          name: q,
          acceptedAnswer: { '@type': 'Answer', text: a },
        })),
      },
    ],
  }
}

function jsonLd(): string {
  // A data block, never executed, so the CSP's script-src 'self' doesn't apply. `<` is escaped so text can't close it.
  const json = JSON.stringify(structuredData()).replace(/</g, '\\u003c')
  return `<script type="application/ld+json">${json}</script>`
}

export function robotsTxt(): string {
  return `User-agent: *\nAllow: /\n\nSitemap: ${SITE_URL}/sitemap.xml\n`
}

export function sitemapXml(): string {
  const urls = PAGES.map((p) => `  <url><loc>${url(p.path)}</loc></url>`).join('\n')
  return `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls}\n</urlset>\n`
}

function esc(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}
