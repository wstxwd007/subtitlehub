// Keep editable updates separate from the server's display/status response.
// Explicitly select public fields rather than spreading a GET response.
type Endpoint = { enabled: boolean; base_url: string };
type SubHD = Endpoint & { mirror_urls: string[]; request_interval_seconds: number; timeout_seconds: number; cooldown_seconds: number };
type Custom = Endpoint & { id: string; name: string; type: string; mirror_urls?: string[]; request_interval_seconds?: number; timeout_seconds?: number; cooldown_seconds?: number };
type ConfigSource<S extends { proxy_url: string }> = { revision: number; settings: S; providers: { subhd: SubHD; assrt: Endpoint; opensubtitles: Endpoint; custom: Custom[]; removed_providers: string[]; search_order: string[]; download_order: string[] } };

export function buildConfigUpdate<S extends { proxy_url: string }>(config: ConfigSource<S>) {
  const p = config.providers;
  const endpoint = (v: Endpoint) => ({ enabled: v.enabled, base_url: v.base_url });
  return {
    revision: config.revision,
    settings: { ...config.settings },
    providers: {
      subhd: { ...endpoint(p.subhd), mirror_urls: [...p.subhd.mirror_urls], request_interval_seconds: p.subhd.request_interval_seconds, timeout_seconds: p.subhd.timeout_seconds, cooldown_seconds: p.subhd.cooldown_seconds },
      assrt: endpoint(p.assrt), opensubtitles: endpoint(p.opensubtitles),
      custom: p.custom.map(v => ({ id: v.id, name: v.name, type: v.type, ...endpoint(v), mirror_urls: [...(v.mirror_urls || [])], request_interval_seconds: v.request_interval_seconds, timeout_seconds: v.timeout_seconds, cooldown_seconds: v.cooldown_seconds })),
      removed_providers: [...p.removed_providers], search_order: [...p.search_order], download_order: [...p.download_order]
    }
  };
}

// A credential action must target the saved endpoint, not an unsaved edit.
export function credentialEndpoints<S extends { proxy_url: string }>(config: ConfigSource<S>): Record<string, string> {
  const p = config.providers;
  const result: Record<string, string> = Object.create(null);
  result['@proxy'] = JSON.stringify(['proxy', config.settings.proxy_url]);
  for (const id of ['subhd', 'assrt', 'opensubtitles'] as const) {
    if (!p.removed_providers.includes(id)) result[id] = JSON.stringify([id, p[id].base_url, id === 'subhd' ? p.subhd.mirror_urls : []]);
  }
  for (const v of p.custom) result[v.id] = JSON.stringify([v.type, v.base_url, v.mirror_urls || []]);
  return result;
}
