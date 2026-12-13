import { describe, expect, it } from 'vitest';
import { gameSocket } from '../../mocks/handlers';
import { server } from '../../mocks/server';

// Proves the MSW WebSocket setup intercepts the game socket in tests; FE-01 builds useGameSocket on top of it.
describe('MSW game socket', () => {
  it('intercepts /ws and lets a handler talk to the client', async () => {
    server.use(
      gameSocket.addEventListener('connection', ({ client }) => {
        client.addEventListener('message', (event) => {
          if (typeof event.data === 'string') client.send(`echo:${event.data}`);
        });
      }),
    );

    const socket = new WebSocket('ws://localhost/ws');
    const reply = new Promise<string>((resolve, reject) => {
      socket.addEventListener('message', (event) => {
        if (typeof event.data === 'string') resolve(event.data);
      });
      socket.addEventListener('error', () => reject(new Error('socket error')));
    });
    socket.addEventListener('open', () => socket.send('hello'));

    await expect(reply).resolves.toBe('echo:hello');
    socket.close();
  });
});
