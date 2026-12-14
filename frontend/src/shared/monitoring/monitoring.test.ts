import { afterEach, describe, expect, it, vi } from 'vitest'
import { reportError, resetMonitoringForTests, startMonitoring, type MonitorConfig } from './index'
import { redactQuoted, scrubBreadcrumb, scrubEvent, stripQuery } from './scrub'

const config: MonitorConfig = {
  dsn: 'https://pub@o1.ingest.de.sentry.io/43',
  tunnel: '/api/monitor',
  environment: 'test',
  release: 'humai@abc',
  tracesSampleRate: 0.1,
}

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))

afterEach(() => resetMonitoringForTests())

describe('startMonitoring', () => {
  it('loads the SDK only when the server has it on, and replays errors caught before that', async () => {
    const report = vi.fn()
    const start = vi.fn(() => report)
    reportError(new Error('early'), 'in App')
    expect(await startMonitoring(() => json(config), () => Promise.resolve({ start }))).toBe(true)
    expect(start).toHaveBeenCalledWith(config)
    expect(report).toHaveBeenCalledWith(new Error('early'), 'in App')
    reportError(new Error('later'))
    expect(report).toHaveBeenCalledTimes(2)
  })

  it('stays off on 404, a bad config or a network error, and never loads the SDK', async () => {
    for (const fetchImpl of [
      () => json({}, 404),
      () => json({ dsn: 'x', tunnel: 'https://elsewhere.example/', tracesSampleRate: 1, environment: '', release: '' }),
      () => Promise.reject(new Error('offline')),
    ]) {
      resetMonitoringForTests()
      const load = vi.fn()
      expect(await startMonitoring(fetchImpl, load)).toBe(false)
      expect(load).not.toHaveBeenCalled()
    }
  })

  it('drops errors once it knows monitoring is off', async () => {
    const start = vi.fn()
    await startMonitoring(() => json({}, 404), () => Promise.resolve({ start }))
    reportError(new Error('x'))
    expect(start).not.toHaveBeenCalled()
  })
})

describe('scrub', () => {
  const chat = 'meet me at 5 my number is 0790000000'

  it('redacts quoted text, as JSON.parse errors quote their input', () => {
    expect(redactQuoted(`Unexpected token 'm', "${chat}" is not valid JSON`)).toBe(
      'Unexpected token "[redacted]", "[redacted]" is not valid JSON',
    )
  })

  it('strips query strings, fragments and credentials', () => {
    expect(stripQuery('https://u:p@humai.example/?mock=bot#x')).toBe('https://humai.example/')
    expect(stripQuery('/api/stats?x=1')).toBe('/api/stats')
  })

  it('drops console breadcrumbs and keeps only method, status and bare URLs', () => {
    expect(scrubBreadcrumb({ category: 'console', message: chat })).toBeNull()
    expect(
      scrubBreadcrumb({ category: 'fetch', data: { url: '/api/stats?x=1', method: 'GET', status_code: 200, body: chat } }),
    ).toEqual({ category: 'fetch', data: { url: '/api/stats', method: 'GET', status_code: 200 } })
  })

  it('removes the user, extra data, headers other than User-Agent, and quoted text from events', () => {
    const event = scrubEvent({
      user: { ip_address: '{{auto}}', id: 'u' },
      extra: { draft: chat },
      message: `sent '${chat}'`,
      request: { url: 'https://humai.example/?mock=bot', headers: { 'User-Agent': 'UA', Referer: 'https://x/?q' } },
      exception: { values: [{ type: 'SyntaxError', value: `"${chat}" is not valid JSON` }] },
      breadcrumbs: [{ category: 'console', message: chat }, { category: 'ui.click', message: 'button.send' }],
    })
    expect(JSON.stringify(event)).not.toContain('0790000000')
    expect(event.user).toBeUndefined()
    expect(event.extra).toBeUndefined()
    expect(event.request).toEqual({ url: 'https://humai.example/', headers: { 'User-Agent': 'UA' } })
    expect(event.breadcrumbs).toEqual([{ category: 'ui.click', message: 'button.send' }])
  })
})
