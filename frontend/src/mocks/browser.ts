import { setupWorker } from 'msw/browser'
import { handlers } from './handlers'
import { statsHandler, statsVariantFromLocation } from './stats'

// Dev only: imported dynamically from main.tsx behind import.meta.env.DEV.
export const worker = setupWorker(...handlers, statsHandler(statsVariantFromLocation()))
