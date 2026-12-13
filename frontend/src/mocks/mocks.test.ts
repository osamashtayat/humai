import { ws } from 'msw'
import { describe, expect, it } from 'vitest'
import { server } from './node'

// Proves MSW intercepts WebSocket in Vitest, which FE-01's socket hook tests rely on.
describe('MSW WebSocket mocks', () => {
  it('intercepts a socket and answers frames', async () => {
    const echo = ws.link('ws://localhost/echo')
    server.use(
      echo.addEventListener('connection', ({ client }) => {
        client.addEventListener('message', (event) => client.send(`echo:${String(event.data)}`))
      }),
    )

    const socket = new WebSocket('ws://localhost/echo')
    const reply = await new Promise<string>((resolve, reject) => {
      socket.addEventListener('open', () => socket.send('ping'))
      socket.addEventListener('message', (event) => resolve(String(event.data)))
      socket.addEventListener('error', () => reject(new Error('socket error')))
    })
    socket.close()

    expect(reply).toBe('echo:ping')
  })
})
