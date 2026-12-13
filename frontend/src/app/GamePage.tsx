import { useState } from 'react'
import { type UseGameOptions, useGame } from '../features/game/useGame'
import { GameScreens } from './GameScreens'

/** The game: the socket and reducer (useGame) plus the screen for the current phase. */
export function GamePage({ game }: { game?: UseGameOptions }) {
  const { state, actions } = useGame(game)
  // Kept while the page lives, so "Play again" and a return to the landing page don't ask twice.
  const [ageConfirmed, setAgeConfirmed] = useState(false)
  return <GameScreens state={state} actions={actions} ageConfirmed={ageConfirmed} onAgeConfirmedChange={setAgeConfirmed} />
}
