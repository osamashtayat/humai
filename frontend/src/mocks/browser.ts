import { setupWorker } from 'msw/browser'
import { scenarioFromLocation, scenarioInfo } from './game'
import { createHandlers } from './handlers'
import { statsHandler, statsVariantFromLocation } from './stats'

// Dev only: imported dynamically from main.tsx behind import.meta.env.DEV.
const scenario = scenarioFromLocation()
console.info(`[mocks] partner scenario "${scenario}": ${scenarioInfo[scenario]}. Switch with ?mock=<name>.`)

export const worker = setupWorker(...createHandlers(scenario), statsHandler(statsVariantFromLocation()))
