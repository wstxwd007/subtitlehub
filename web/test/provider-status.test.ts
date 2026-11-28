import assert from 'node:assert/strict';
import test from 'node:test';

import { providerRuntimeSummary, providerTestNotice, type ProviderTestStatus } from '../src/provider-status.ts';

function status(overrides: Partial<ProviderTestStatus> = {}): ProviderTestStatus {
  return {
    name: 'ASSRT 射手网',
    state: 'unavailable',
    message: '搜索能力异常',
    search_healthy: false,
    search_message: '',
    download_healthy: false,
    download_verified: false,
    ...overrides
  };
}

test('single-provider failure toast prefers the concrete search error without duplicating its name', () => {
  const notice = providerTestNotice(status({
    search_message: 'ASSRT 射手网 TLS 证书已过期，请等待上游续签证书'
  }));
  assert.deepEqual(notice, {
    message: 'ASSRT 射手网：TLS 证书已过期，请等待上游续签证书',
    kind: 'error'
  });
  assert.doesNotMatch(notice.message, /搜索能力异常/);
});

test('healthy provider keeps the normal success toast', () => {
  assert.deepEqual(providerTestNotice(status({ state: 'healthy', search_healthy: true })), {
    message: 'ASSRT 射手网 检测正常',
    kind: 'success'
  });
});

test('unchecked or search-healthy download-pending states are not reported as failures', () => {
  assert.equal(providerTestNotice(status({ state: 'unchecked', message: '等待真实下载验证' })).kind, 'success');
  assert.equal(providerTestNotice(status({ state: 'degraded', search_healthy: true, message: '真实下载待首次任务验证' })).kind, 'success');
});

test('active provider cooldown shows failure duration and automatic retry timing', () => {
  const runtime = providerRuntimeSummary(status({
    failure_since: '2026-08-29T11:30:00Z',
    retry_at: '2026-08-29T11:45:00Z',
    consecutive_failures: 1
  }), new Date('2026-08-29T11:38:00Z'));
  assert.equal(runtime, '故障持续 8 分钟 · 约 7 分钟后自动重试');
});

test('failure without retry_at does not invent an automatic retry', () => {
  const runtime = providerRuntimeSummary(status({
    failure_since: '2026-08-29T11:30:00Z'
  }), new Date('2026-08-29T11:38:00Z'));
  assert.equal(runtime, '故障持续 8 分钟');
  assert.doesNotMatch(runtime, /自动重试/);
});

test('healthy and recovered providers hide stale failure assistance', () => {
  assert.equal(providerRuntimeSummary(status({
    state: 'healthy',
    search_healthy: true,
    failure_since: '2026-08-29T11:30:00Z',
    retry_at: '2026-08-29T11:45:00Z'
  }), new Date('2026-08-29T11:38:00Z')), '');
  assert.equal(providerRuntimeSummary(status({
    state: 'unchecked',
    search_healthy: true,
    failure_since: undefined,
    retry_at: undefined,
    last_failure_at: '2026-08-29T11:30:00Z'
  }), new Date('2026-08-29T11:38:00Z')), '');
});
