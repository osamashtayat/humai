// A dropped socket mid-round: the client reconnects on its own and asks to resume the round with its token.
import { expect, test } from '@playwright/test'
import { findSession, newPlayer, send, waitForRound } from './game'

test('after a dropped socket the client reconnects and resumes', async ({ browser }) => {
  const player = await newPlayer(browser, '203.0.113.40')

  // Every socket goes through the test, which can cut the browser's side of it to simulate a dropped connection.
  const sockets: { types: string[]; drop: () => Promise<void> }[] = []
  await player.routeWebSocket('**/ws', (ws) => {
    const server = ws.connectToServer()
    const types: string[] = []
    ws.onMessage((message) => {
      try {
        types.push(JSON.parse(String(message)).type)
      } catch {
        types.push('?')
      }
      server.send(message)
    })
    sockets.push({
      types,
      drop: async () => {
        await server.close()
        await ws.close({ code: 4000, reason: 'test drop' })
      },
    })
  })

  await findSession(player)
  await waitForRound(player)
  await send(player, 'still there?')

  await sockets[0]!.drop()
  await expect(player.getByText('Reconnecting…')).toBeVisible()
  await expect.poll(() => sockets.length, { timeout: 20_000 }).toBeGreaterThan(1)
  await expect.poll(() => sockets[1]!.types[0]).toBe('resume')

  // Until BE-06 the server answers every resume with session.expired, which the client shows as the end of the chat.
  // Once BE-06 lands the round goes on. Either way the client must leave the reconnecting state for a real one.
  const chatGoesOn = player.getByLabel('Message').and(player.locator('input:enabled'))
  const chatEnded = player.getByRole('heading', { name: 'Your chat ended.' })
  await expect(chatGoesOn.or(chatEnded)).toBeVisible()
  await expect(player.getByText('Reconnecting…')).toBeHidden()
})
