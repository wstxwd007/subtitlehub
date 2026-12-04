import { defineConfig } from '@playwright/test';

const baseline = process.env.ADAPTIVE_BASELINE === '1';
const real = Boolean(process.env.ADAPTIVE_REAL_URL);
const r1 = process.env.ADAPTIVE_R1_BUILD === '1' || process.env.ADAPTIVE_R1_REFERENCE === '1';
const r2 = process.env.ADAPTIVE_R2_BUILD === '1';
const r3 = process.env.ADAPTIVE_R3_BUILD === '1';
const evidence = r3 ? '../.build/candidate-r3' : r2 ? '../.build/candidate-r2' : r1 ? '../.build/candidate-r1' : '../.build/adaptive-ui';
const stage = (real ? 'real-auth' : process.env.ADAPTIVE_R1_REFERENCE === '1' ? 'before' : baseline ? 'baseline' : 'adaptive') +
  (process.env.ADAPTIVE_REPORT_VARIANT === 'firefox' ? '-firefox' : process.env.ADAPTIVE_REPORT_VARIANT === 'linux' ? '-linux' : '');

export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  expect: { timeout: 5_000 },
  workers: 2,
  outputDir: evidence + '/results/' + stage,
  reporter: [['list'], ['html', { outputFolder: evidence + '/report/' + stage, open: 'never' }],
    ...(r3 ? [['json', { outputFile: evidence + '/report/' + stage + '.json' }] as const] : [])],
  snapshotPathTemplate: '{testDir}/visual-baseline/{platform}/{projectName}/{arg}{ext}',
  use: { locale: 'zh-CN', timezoneId: 'Asia/Shanghai', reducedMotion: 'reduce', trace: 'retain-on-failure', screenshot: 'only-on-failure' },
  globalSetup: real ? undefined : './e2e/serve.mjs',
  projects: [
    { name: 'chromium', use: { browserName: 'chromium' } },
    { name: 'webkit', use: { browserName: 'webkit' } },
    { name: 'firefox', use: { browserName: 'firefox' } }
  ]
});
