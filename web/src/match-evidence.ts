export type EvidenceChip = {
  label: string;
  tone: 'neutral' | 'positive' | 'negative' | 'warning';
  category: 'method' | 'identity' | 'release';
};

function record(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

export function matchEvidenceChips(value: unknown): EvidenceChip[] {
  const result = record(value);
  if (!result) return [];
  const chips: EvidenceChip[] = [];
  const methodLabels: Record<string, string> = {
    moviehash: 'MovieHash 命中',
    imdb: 'IMDb 检索',
    tmdb: 'TMDB 检索',
    title: '标题检索'
  };
  const method = typeof result.match_method === 'string' ? result.match_method : '';
  if (methodLabels[method]) chips.push({ label: methodLabels[method], tone: method === 'moviehash' ? 'positive' : 'neutral', category: 'method' });

  const identity = record(result.identity_fit);
  const identityStates = {
    title: typeof identity?.title === 'string' ? identity.title : 'unknown',
    imdb: typeof identity?.imdb === 'string' ? identity.imdb : 'unknown',
    tmdb: typeof identity?.tmdb === 'string' ? identity.tmdb : 'unknown',
    year: typeof identity?.year === 'string' ? identity.year : 'unknown',
    season: typeof identity?.season === 'string' ? identity.season : 'unknown',
    episode: typeof identity?.episode === 'string' ? identity.episode : 'unknown'
  };
  const identityLabels: Record<string, Record<string, EvidenceChip>> = {
    title: {
      similar: { label: '片名相似', tone: 'positive', category: 'identity' },
      none: { label: '片名无直接相似证据', tone: 'neutral', category: 'identity' }
    },
    imdb: {
      exact: { label: 'IMDb 一致', tone: 'positive', category: 'identity' },
      conflict: { label: 'IMDb 冲突', tone: 'negative', category: 'identity' }
    },
    tmdb: {
      exact: { label: 'TMDB 一致', tone: 'positive', category: 'identity' },
      conflict: { label: 'TMDB 冲突', tone: 'negative', category: 'identity' }
    },
    year: {
      exact: { label: '年份一致', tone: 'positive', category: 'identity' },
      conflict: { label: '年份不同', tone: 'negative', category: 'identity' }
    },
    season: {
      exact: { label: '季数一致', tone: 'positive', category: 'identity' },
      conflict: { label: '季数不同', tone: 'negative', category: 'identity' }
    },
    episode: {
      exact: { label: '集数一致', tone: 'positive', category: 'identity' },
      conflict: { label: '集数不同', tone: 'negative', category: 'identity' }
    }
  };
  const identityKeys: Array<keyof typeof identityStates> = ['title'];
  if (identityStates.imdb !== 'unknown') identityKeys.push('imdb');
  if (identityStates.tmdb !== 'unknown') identityKeys.push('tmdb');
  identityKeys.push('year', 'season', 'episode');
  for (const key of identityKeys) {
    let chip = identityLabels[key][identityStates[key]];
    if (key === 'title' && identityStates.title === 'similar') {
      const labels: Record<string,string> = { exact: '片名完全一致', high: '片名高度一致', medium: '片名中度一致', low: '片名部分一致' };
      const label = typeof identity?.title_strength === 'string' ? labels[identity.title_strength] : '';
      if (label) chip = { label, tone: 'positive', category: 'identity' };
    }
    if (key === 'year' && identityStates.year === 'conflict' &&
        (identityStates.imdb === 'exact' || identityStates.tmdb === 'exact' || identity?.strong_conflict !== true)) {
      chip = { label: '年份元数据不同', tone: 'neutral', category: 'identity' };
    }
    if (chip) chips.push(chip);
  }

  const fit = record(result.release_fit);
  const source = typeof fit?.source === 'string' ? fit.source : 'unknown';
  const resolution = typeof fit?.resolution === 'string' ? fit.resolution : 'unknown';
  const releaseGroup = typeof fit?.release_group === 'string' ? fit.release_group : 'unknown';
  const edition = typeof fit?.edition === 'string' ? fit.edition : 'unknown';
  const sourceLabels: Record<string, EvidenceChip> = {
    exact: { label: '片源一致', tone: 'positive', category: 'release' },
    family: { label: '片源同族', tone: 'positive', category: 'release' },
    conflict: { label: '片源不同', tone: 'negative', category: 'release' }
  };
  const resolutionLabels: Record<string, EvidenceChip> = {
    exact: { label: '分辨率一致', tone: 'positive', category: 'release' },
    conflict: { label: '分辨率不同', tone: 'warning', category: 'release' }
  };
  const releaseGroupLabels: Record<string, EvidenceChip> = {
    exact: { label: '发布组一致', tone: 'positive', category: 'release' },
    different: { label: '发布组不同', tone: 'warning', category: 'release' }
  };
  const editionLabels: Record<string, EvidenceChip> = {
    exact: { label: '版本一致', tone: 'positive', category: 'release' },
    conflict: { label: '剪辑版本不同', tone: 'negative', category: 'release' }
  };
  if (sourceLabels[source]) chips.push(sourceLabels[source]);
  if (resolutionLabels[resolution]) chips.push(resolutionLabels[resolution]);
  if (releaseGroupLabels[releaseGroup]) chips.push(releaseGroupLabels[releaseGroup]);
  if (editionLabels[edition]) chips.push(editionLabels[edition]);
  if (result.ai_translated === true || result.machine_translated === true) {
    chips.push({ label: 'AI / 机器翻译', tone: 'neutral', category: 'release' });
  }
  return chips;
}
