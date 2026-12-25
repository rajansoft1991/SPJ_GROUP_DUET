// Run with the repository Node version and --experimental-transform-types.
// Exercise the shipped API client with a local transport and no network access.
import test from 'node:test';
import assert from 'node:assert/strict';
import { register } from 'node:module';

register('./retries-resolve.mjs', import.meta.url);
const { api } = await import('../../frontend/src/lib/api.ts');

test('F32 sensitive writes stop on transport failure and server errors', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => { throw new TypeError('offline'); });
  const revoke = () => api('/me/sessions/fixture', {method:'DELETE'});
  await assert.rejects(revoke(), TypeError);
  assert.equal(fetch.mock.callCount(), 1);
  fetch.mock.mockImplementation(async () => new Response(null, {status:503}));
  await assert.rejects(revoke(), {status:503});
  assert.equal(fetch.mock.callCount(), 2);
});

test('F32 an expired session gets only one refresh and one retry', async t => {
  const calls = [];
  const previous = globalThis.window;
  globalThis.window = {setTimeout};
  t.after(() => {
    if (previous === undefined) delete globalThis.window;
    else globalThis.window = previous;
  });
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    calls.push([path, options.method]);
    return new Response(null, {status:path === '/api/v1/auth/refresh' ? 204 : 401});
  });
  await assert.rejects(api('/me', {method:'GET'}), {status:401});
  assert.deepEqual(calls, [['/api/v1/me','GET'],['/api/v1/auth/refresh','POST'],['/api/v1/me','GET']]);
});
