import { defineConfig } from '@playwright/test';

const baseline = process.env.ADAPTIVE_BASELINE === '1';
const real = Boolean(process.env.ADAPTIVE_REAL_URL);
const stage = (real ? 'real-auth' : baseline ? 'baseline' : 'adaptive') +
  (process.env.ADAPTIVE_REPORT_VARIANT === 'firefox' ? '-firefox' : '');

export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  expect: { timeout: 5_000 },
  workers: 2,
  outputDir: '../.build/adaptive-ui/results/' + stage,
  reporter: [['list'], ['html', { outputFolder: '../.build/adaptive-ui/report/' + stage, open: 'never' }]],
  use: { locale: 'zh-CN', timezoneId: 'Asia/Shanghai', reducedMotion: 'reduce', trace: 'retain-on-failure', screenshot: 'only-on-failure' },
  globalSetup: real ? undefined : './e2e/serve.mjs',
  projects: [
    { name: 'chromium', use: { browserName: 'chromium' } },
    { name: 'webkit', use: { browserName: 'webkit' } },
    { name: 'firefox', use: { browserName: 'firefox' } }
  ]
});
