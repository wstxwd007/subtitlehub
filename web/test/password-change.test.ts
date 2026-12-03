import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { passwordChangeError, submitPasswordChange } from '../src/password-change.ts';

const old = 'correct horse battery staple';
const next = 'new secure administrator password';
const csrf = 'test-csrf-token';

test('password change checks current password, strength, confirmation and UTF-8 byte bounds', () => {
  assert.equal(passwordChangeError(old,next,next),'');
  assert.ok(passwordChangeError('',next,next));
  assert.ok(passwordChangeError('字'.repeat(400),next,next));
  assert.ok(passwordChangeError(old,'short','short'));
  assert.ok(passwordChangeError(old,next,'different'));
  assert.ok(passwordChangeError(old,'字'.repeat(400),'字'.repeat(400)));
});
test('invalid or unauthenticated form never sends a password change request', async () => {
  const request: typeof fetch = async () => { assert.fail('unexpected fetch'); };
  await assert.rejects(submitPasswordChange('',next,next,csrf,request));
  await assert.rejects(submitPasswordChange(old,next,'different',csrf,request));
  await assert.rejects(submitPasswordChange(old,next,next,'',request));
});
test('request includes all three fields with CSRF, and requires explicit logout success', async () => {
  const request: typeof fetch = async (url, options) => {
    assert.equal(url,'/api/auth/password');
    assert.equal(options?.method,'POST');
    assert.equal(options?.credentials,'same-origin');
    assert.equal(new Headers(options?.headers).get('X-CSRF-Token'),csrf);
    assert.deepEqual(JSON.parse(String(options?.body)),{current_password:old,password:next,confirm_password:next});
    return Response.json({ok:true,data:{authenticated:false}});
  };
  await submitPasswordChange(old,next,next,csrf,request);
  await assert.rejects(submitPasswordChange(old,next,next,csrf,async () => Response.json({ok:true,data:{}})));
});
test('password errors do not echo server response secrets', async () => {
  for (const status of [400,401,403,422,429,500]) {
    await assert.rejects(submitPasswordChange(old,next,next,csrf,async () => Response.json({ok:false,error:old+next},{status})), (error: Error) => !error.message.includes(old)&&!error.message.includes(next));
  }
});
test('account form uses masked inputs and appropriate autocomplete instead of browser prompt', () => {
  const app = readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8');
  const form = readFileSync(new URL('../src/PasswordChange.svelte',import.meta.url),'utf8');
  assert.doesNotMatch(app,/window\.prompt\(['"]请输入新的管理员密码/);
  assert.match(app,/<PasswordChange \{csrfToken\} onSuccess=\{passwordChanged\}/);
  assert.equal((form.match(/<input[^>]+type="password"/g)||[]).length,3);
  assert.equal((form.match(/autocomplete="new-password"/g)||[]).length,2);
  assert.match(form,/autocomplete="current-password"/);
  assert.match(form,/on:submit\|preventDefault=\{submit\}/);
  assert.match(form,/current = password = confirmation = error = ''/);
});
