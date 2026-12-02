import assert from 'node:assert/strict';
import test from 'node:test';
import { buildConfigUpdate, credentialEndpoints } from '../src/config-update.ts';
function fixture() {
  return { revision: 7, settings: { proxy_url: 'http://proxy.test:8080' }, proxy_credentials_configured: true,
    providers: {
      subhd: { enabled: true, base_url: 'https://subhd.test', mirror_urls: ['https://mirror.test'], request_interval_seconds: 3, timeout_seconds: 30, cooldown_seconds: 120, cookie: 'canary', cookie_configured: true },
      assrt: { enabled: true, base_url: 'https://assrt.test', token: 'canary', token_configured: true },
      opensubtitles: { enabled: true, base_url: 'https://os.test', api_key: 'canary', username: 'canary', password: 'canary', username_configured: true },
      custom: [{ id: 'custom1', name: 'Custom', type: 'assrt', enabled: true, base_url: 'https://custom.test', token: 'canary' }],
      removed_providers: [], search_order: ['subhd'], download_order: ['subhd']
    }
  };
}
test('public PUT payload never spreads Provider credential or display fields', () => {
  const config = fixture(); const payload = buildConfigUpdate(config);
  assert.equal(payload.revision, 7); assert.equal(payload.providers.assrt.base_url, config.providers.assrt.base_url);
  assert.doesNotMatch(JSON.stringify(payload), /canary|configured|"token"|"api_key"|"username"|"password"|"cookie"/);
});
test('credential target signature changes for unsaved endpoint and protocol edits', () => {
  const c = fixture(); const saved = credentialEndpoints(c);
  c.providers.custom[0].type = 'opensubtitles'; c.providers.subhd.mirror_urls.push('https://new.test');
  assert.notEqual(credentialEndpoints(c).custom1, saved.custom1);
  assert.notEqual(credentialEndpoints(c).subhd, saved.subhd);
  assert.equal(credentialEndpoints(c).assrt, saved.assrt);
  c.settings.proxy_url = 'http://newproxy.test:8080'; assert.notEqual(credentialEndpoints(c)['@proxy'], saved['@proxy']);
});
