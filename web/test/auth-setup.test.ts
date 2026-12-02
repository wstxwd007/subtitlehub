import test from 'node:test';
import assert from 'node:assert/strict';
import { setupPasswordError, submitAdminSetup } from '../src/auth-setup.ts';

const code = 'a'.repeat(48);
const password = 'correct horse battery staple';

test('setup validates Unicode length, byte bound and confirmation', () => {
  assert.equal(setupPasswordError('字'.repeat(12), '字'.repeat(12)), '');
  assert.ok(setupPasswordError('短', '短'));
  assert.ok(setupPasswordError('字'.repeat(400), '字'.repeat(400)));
  assert.ok(setupPasswordError(password, 'mismatch'));
});

test('setup posts only the expected same-origin JSON fields', async () => {
  const request: typeof fetch = async (url, options) => {
    assert.equal(url, '/api/auth/setup');
    assert.equal(options?.method, 'POST');
    assert.equal(options?.credentials, 'same-origin');
    assert.deepEqual(JSON.parse(String(options?.body)), {code, password, confirm_password: password});
    return Response.json({ok:true,data:{initialized:true}});
  };
  await submitAdminSetup(` ${code} `, password, password, request);
});

test('invalid form never sends a setup request', async () => {
  const request: typeof fetch = async () => { assert.fail('unexpected network request'); };
  await assert.rejects(submitAdminSetup('bad', password, password, request));
  await assert.rejects(submitAdminSetup(code, password, 'bad', request));
});

test('setup rejects replay and malformed success without echoing secret response', async () => {
  const conflict: typeof fetch = async () => Response.json({ok:false,error:code},{status:409});
  await assert.rejects(submitAdminSetup(code,password,password,conflict), (error: Error) => !error.message.includes(code));
  const malformed: typeof fetch = async () => Response.json({ok:true,data:{}});
  await assert.rejects(submitAdminSetup(code,password,password,malformed));
});
