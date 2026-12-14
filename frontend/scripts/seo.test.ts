/// <reference lib="dom" />
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { FAQ } from '../src/features/landing/about'
import { HOME, PAGES, SITE_URL, renderPage, robotsTxt, sitemapXml, structuredData } from './seo'

const template = readFileSync(path.resolve(__dirname, '../index.html'), 'utf8')

function parse(html: string): Document {
  return new DOMParser().parseFromString(html, 'text/html')
}

describe('seo (FE-11)', () => {
  it.each(PAGES)('gives $path its own title, description, canonical URL and share tags', (page) => {
    const doc = parse(renderPage(template, page))
    const expectedUrl = page.path === '/' ? `${SITE_URL}/` : SITE_URL + page.path
    expect(doc.title).toBe(page.title)
    expect(doc.querySelector('meta[name="description"]')?.getAttribute('content')).toBe(page.description)
    expect(doc.querySelector('link[rel="canonical"]')?.getAttribute('href')).toBe(expectedUrl)
    expect(doc.querySelector('meta[property="og:url"]')?.getAttribute('content')).toBe(expectedUrl)
    expect(doc.querySelector('meta[property="og:image"]')?.getAttribute('content')).toBe(`${SITE_URL}/og.png`)
    expect(doc.querySelector('link[rel="icon"][type="image/svg+xml"]')).not.toBeNull()
    expect(doc.querySelector('#root h1')).not.toBeNull()
    expect(doc.documentElement.innerHTML).not.toContain('<!--seo-')
  })

  it('writes the landing text and every FAQ answer into the home page, with matching FAQPage data', () => {
    const doc = parse(renderPage(template, HOME))
    const text = doc.getElementById('root')?.textContent ?? ''
    expect(text).toContain('Human or AI?')
    for (const { q, a } of FAQ) {
      expect(text).toContain(q)
      expect(text).toContain(a)
    }
    const blocks = [...doc.querySelectorAll('script[type="application/ld+json"]')]
    expect(blocks).toHaveLength(1)
    expect(JSON.parse(blocks[0]?.textContent ?? '')).toEqual(structuredData())
    const graph = (structuredData() as { '@graph': { '@type': string; mainEntity?: unknown[] }[] })['@graph']
    expect(graph.find((n) => n['@type'] === 'FAQPage')?.mainEntity).toHaveLength(FAQ.length)
  })

  it('keeps structured data off the legal pages', () => {
    for (const page of PAGES.filter((p) => p !== HOME)) {
      expect(renderPage(template, page)).not.toContain('application/ld+json')
    }
  })

  it('lists every page in the sitemap and points robots.txt at it', () => {
    for (const page of PAGES) {
      expect(sitemapXml()).toContain(`<loc>${page.path === '/' ? `${SITE_URL}/` : SITE_URL + page.path}</loc>`)
    }
    expect(robotsTxt()).toContain(`Sitemap: ${SITE_URL}/sitemap.xml`)
    expect(robotsTxt()).toMatch(/^User-agent: \*\nAllow: \//)
  })
})
