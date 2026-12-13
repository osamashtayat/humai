import { useEffect, useMemo, useRef } from 'react'
import type { ClientEvent, ServerEvent } from '../protocol/types'
import { type ConnectionStatus, GameConnection, type GameConnectionOptions, defaultGameSocketUrl } from './gameConnection'

export interface GameSocketHandlers {
  onEvent: (event: ServerEvent) => void
  onStatus: (status: ConnectionStatus) => void
  onLost: () => void
}

export type GameSocketOptions = Partial<Omit<GameConnectionOptions, keyof GameSocketHandlers>>

export interface GameSocket {
  /** Typed send. find_session opens the socket; false means the event couldn't go out now. */
  send: (event: ClientEvent) => boolean
  /** Close on purpose and never resume (hidden-tab AFK). */
  endSession: () => void
}

/**
 * The only way the UI talks to the server (plan §1.3). One connection per mounted hook, closed on unmount.
 * Handlers may change between renders; the latest ones are always called. Options are read once, on mount.
 */
export function useGameSocket(handlers: GameSocketHandlers, options: GameSocketOptions = {}): GameSocket {
  const handlersRef = useRef(handlers)
  useEffect(() => {
    handlersRef.current = handlers
  })
  const optionsRef = useRef(options)
  const connRef = useRef<GameConnection | null>(null)

  useEffect(() => {
    const conn = new GameConnection({
      url: defaultGameSocketUrl(),
      ...optionsRef.current,
      onEvent: (e) => handlersRef.current.onEvent(e),
      onStatus: (s) => handlersRef.current.onStatus(s),
      onLost: () => handlersRef.current.onLost(),
    })
    connRef.current = conn
    conn.attach()
    return () => {
      conn.dispose()
      connRef.current = null
    }
  }, [])

  return useMemo(
    () => ({
      send: (event) => connRef.current?.send(event) ?? false,
      endSession: () => connRef.current?.endSession(),
    }),
    [],
  )
}
