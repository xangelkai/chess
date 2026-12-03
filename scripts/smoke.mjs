import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { setTimeout as delay } from 'node:timers/promises';

const [executable, ...args] = process.argv.slice(2);
assert.ok(executable, 'Pass the path to the Maia Local binary');
const data = await mkdtemp(join(tmpdir(), 'maia-smoke-'));
const app = spawn(resolve(executable), ['-port', '0', '-data', data, ...args], {
  stdio: ['ignore', 'pipe', 'inherit'],
  env: {
    ...process.env,
    HTTP_PROXY: 'http://127.0.0.1:1',
    HTTPS_PROXY: 'http://127.0.0.1:1',
    NO_PROXY: '',
  },
});
const closed = once(app, 'close').catch(() => {});
const output = createInterface({ input: app.stdout });

try {
  const [line] = await once(output, 'line', { signal: AbortSignal.timeout(15_000) });
  const origin = line.match(/http:\/\/127\.0\.0\.1:\d+/)?.[0];
  assert.ok(origin, 'The app should bind to loopback and print its URL');

  async function request(path, body, expected = 200) {
    const response = await fetch(origin + path, {
      method: body ? 'POST' : 'GET',
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body && JSON.stringify(body),
      signal: AbortSignal.timeout(5_000),
    });
    assert.equal(response.status, expected, path);
    return path.startsWith('/api/') ? response.json() : response.text();
  }

  async function waitForMaia(state) {
    const deadline = Date.now() + 32_000;
    while (state.thinking && Date.now() < deadline) {
      await delay(100);
      state = await request('/api/game');
    }
    assert.equal(state.error, '');
    assert.equal(state.thinking, false);
    return state;
  }

  assert.match(await request('/'), /Maia Local/);
  const localhost = origin.replace('127.0.0.1', 'localhost');
  const localPage = await fetch(localhost, { signal: AbortSignal.timeout(5_000) });
  assert.equal(localPage.status, 200);
  assert.match(await request('/app.css'), /cg-wrap/);
  assert.ok((await request('/app.js')).length > 1000);
  const settings = await request('/api/settings');
  assert.equal(settings.auto, false);
  assert.equal(settings.active, 'v1.0');

  let game = await request('/api/game');
  assert.equal(game.level, 1500);
  assert.ok(game.legal.includes('e2e4'));
  await request('/api/move', { id: game.id, ply: 0, move: 'e2e5' }, 400);
  game = await request('/api/move', { id: game.id, ply: 0, move: 'e2e4' });
  game = await waitForMaia(game);
  assert.equal(game.moves.length, 2);
  assert.equal(game.moves[0], 'e4');
  assert.equal(game.turn, 'white');
  await request('/api/move', { id: game.id, ply: 0, move: 'd2d4' }, 409);

  for (let level = 1100; level <= 1900; level += 100) {
    game = await waitForMaia(await request('/api/new', { color: 'black', level }));
    assert.equal(game.color, 'black');
    assert.equal(game.turn, 'black');
    assert.equal(game.moves.length, 1, `Maia ${level} should play as White`);
  }

  await request('/api/update', {});
  const deadline = Date.now() + 10_000;
  let update = await request('/api/settings');
  while (update.updating && Date.now() < deadline) {
    await delay(100);
    update = await request('/api/settings');
  }
  assert.equal(update.updating, false);
  assert.equal(update.available, 'v1.0');
  assert.match(update.message, /installed Maia is still available/i);
  assert.equal((await request('/api/settings', { auto: true })).auto, true);
  assert.equal((await request('/api/settings', { auto: false })).auto, false);
  console.log('Offline smoke test passed for all nine Maia levels.');
} finally {
  output.close();
  app.kill();
  await closed;
  await rm(data, { recursive: true, force: true });
}
