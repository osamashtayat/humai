import { useCallback, useEffect, useSyncExternalStore } from 'react'
import type { StatsResponse } from '../../shared/protocol/types'
import { fetchStats } from './api'

/** The server caches for 30 s (BE-15), so asking more often only costs requests. */
export const STATS_REFRESH_MS = 30_000

export type StatsState =
  | { status: 'loading'; data: null }
  | { status: 'ready'; data: StatsResponse }
  | { status: 'error'; data: StatsResponse | null }

/**
 * One shared cache for every component that shows stats (landing teaser, reveal panel), so mounting both still makes
 * one request, and no more than one every STATS_REFRESH_MS. A failed refresh keeps the last good numbers.
 */
class StatsStore {
  state: StatsState = { status: 'loading', data: null }
  private fetchedAt = -Infinity
  private inFlight: Promise<void> | null = null
  private readonly listeners = new Set<() => void>()

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  get = () => this.state

  private set(state: StatsState) {
    this.state = state
    for (const l of this.listeners) l()
  }

  /** Fetch unless the cached data is fresh (or `force`, e.g. a Retry button). */
  load(now: number, refreshMs: number, force = false): Promise<void> {
    if (this.inFlight) return this.inFlight
    if (!force && now - this.fetchedAt < refreshMs) return Promise.resolve()
    this.fetchedAt = now
    if (this.state.status === 'error' && !this.state.data) this.set({ status: 'loading', data: null })
    this.inFlight = fetchStats()
      .then((data) => this.set({ status: 'ready', data }))
      .catch(() => this.set({ status: 'error', data: this.state.data }))
      .finally(() => {
        this.inFlight = null
      })
    return this.inFlight
  }

  /** Tests only. */
  reset() {
    this.state = { status: 'loading', data: null }
    this.fetchedAt = -Infinity
    this.inFlight = null
  }
}

export const statsStore = new StatsStore()

export function useStats(refreshMs = STATS_REFRESH_MS): StatsState & { retry: () => void } {
  const state = useSyncExternalStore(statsStore.subscribe, statsStore.get)

  useEffect(() => {
    void statsStore.load(Date.now(), refreshMs)
    const timer = setInterval(() => {
      if (!document.hidden) void statsStore.load(Date.now(), refreshMs)
    }, refreshMs)
    return () => clearInterval(timer)
  }, [refreshMs])

  const retry = useCallback(() => void statsStore.load(Date.now(), refreshMs, true), [refreshMs])
  return { ...state, retry }
}
