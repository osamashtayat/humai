import { ws } from 'msw'

// The game socket, same origin as the page (relative URLs resolve against location in the browser).
// FE-01 adds the scripted partners (chatty human, quick bot, partner leaves, server busy…) here.
export const gameSocket = ws.link('/ws')

export const handlers = [
  gameSocket.addEventListener('connection', () => {
    // No behaviour yet: the connection stays open and silent until FE-01.
  }),
]
