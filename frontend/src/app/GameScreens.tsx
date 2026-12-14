import { useEffect, useState } from 'react'
import { ChatRoom } from '../features/chat'
import { ConnectionNotice } from '../features/game/ConnectionNotice'
import { ErrorScreen } from '../features/game/ErrorScreen'
import { gameErrorText, landingNoticeText } from '../features/game/errorText'
import { type GameState, canReport } from '../features/game/gameReducer'
import { useNow } from '../features/game/useNow'
import type { GameActions } from '../features/game/useGame'
import { Landing } from '../features/landing'
import { ReportSheet } from '../features/report'
import { RevealScreen } from '../features/reveal'
import { Searching } from '../features/searching'
import { VoteScreen } from '../features/vote'
import { Notice } from '../shared/ui/Notice'

export interface GameScreensProps {
  state: GameState
  actions: GameActions
  ageConfirmed: boolean
  onAgeConfirmedChange: (confirmed: boolean) => void
  now?: () => number
}

/** One screen per phase (plan §1.3), from the reducer's state alone. */
export function GameScreens(props: GameScreensProps) {
  const { state, actions } = props
  // The report sheet (D6) sits over the chat, vote or reveal screen; it goes away with the round.
  // Kept per round, so a sheet left open never reappears in the next one.
  const [reportFor, setReportFor] = useState<string | null>(null)
  const roundId = state.round?.roundId ?? null
  const clientNow = useNow(1_000, props.now)
  // Open while a report is still accepted (D6), or to say thanks once it was.
  const sheetAllowed = canReport(state, clientNow) || (state.reported && state.phase !== 'landing' && state.phase !== 'searching')
  const windowClosed = state.notice?.code === 'report.window_closed'
  const sheetOpen = (sheetAllowed || windowClosed) && roundId !== null && reportFor === roundId

  useEffect(() => {
    if (
      (globalThis.scrollY ?? 0) !== 0 ||
      (globalThis.scrollX ?? 0) !== 0 ||
      (globalThis.visualViewport?.offsetTop ?? 0) !== 0
    ) {
      globalThis.scrollTo?.(0, 0)
    }
  }, [state.phase])

  return (
    <>
      {/* Behind the open (modal) sheet the screen is inert: no focus, no clicks, hidden from screen readers. */}
      <div key={state.phase} className="phase" inert={sheetOpen}>
        <PhaseScreen {...props} onReport={() => setReportFor(roundId)} />
      </div>
      {sheetOpen ? (
        <div className="report-overlay">
          <ReportSheet
            onReport={actions.report}
            onClose={() => setReportFor(null)}
            reported={state.reported}
            problem={windowClosed ? gameErrorText('report.window_closed') : null}
          />
        </div>
      ) : null}
    </>
  )
}

function PhaseScreen({
  state,
  actions,
  ageConfirmed,
  onAgeConfirmedChange,
  now,
  onReport,
}: GameScreensProps & { onReport: () => void }) {
  const notice = state.notice ? gameErrorText(state.notice.code) : null
  switch (state.phase) {
    case 'landing':
      return (
        <Landing
          onFind={actions.find}
          ageConfirmed={ageConfirmed}
          onAgeConfirmedChange={onAgeConfirmedChange}
          notice={state.notice ? landingNoticeText(state.notice.code) : null}
          onDismissNotice={actions.dismiss}
        />
      )
    case 'searching':
      return (
        <Searching
          onCancel={actions.cancelSearch}
          notice={
            <>
              <ConnectionNotice connection={state.connection} />
              {notice ? <Notice onDismiss={actions.dismiss}>{notice}</Notice> : null}
            </>
          }
        />
      )
    case 'chatting':
      return <ChatRoom state={state} actions={actions} onReport={onReport} {...(now ? { now } : {})} />
    case 'error':
      return (
        <ErrorScreen
          code={state.error?.code ?? 'protocol.invalid'}
          retryAfterSec={state.error?.retryAfterSec}
          onRetry={() => actions.find(ageConfirmed)}
          onBack={actions.dismiss}
          {...(now ? { now } : {})}
        />
      )
    case 'voting':
      return <VoteScreen state={state} actions={actions} onReport={onReport} {...(now ? { now } : {})} />
    case 'revealed':
      return (
        <RevealScreen
          state={state}
          actions={actions}
          ageConfirmed={ageConfirmed}
          onReport={onReport}
          {...(now ? { now } : {})}
        />
      )
  }
}
