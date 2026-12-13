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

  // The server holds the seat for 15 s and replays what was missed (BE-06): the chat goes on.
  await expect(player.getByLabel('Message').and(player.locator('input:enabled'))).toBeVisible()
  await expect(player.getByRole('heading', { name: 'Your chat ended.' })).toBeHidden()
  await expect(player.getByText('Reconnecting…')).toBeHidden()
})
