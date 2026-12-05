import { expect, test } from '@playwright/test';
import { fixtureNewPassword, fixturePassword } from './fixture';

test.use({ trace: 'off', screenshot: 'off' });

test('isolated Go server bootstrap, login and real password session revocation', async ({ page, browser }, info) => {
  const url = process.env.ADAPTIVE_REAL_URL;
  const code = process.env.ADAPTIVE_SETUP_CODE;
  test.skip(info.project.name !== 'chromium' || !url || !code, 'Requires a fresh, loopback-only Go instance');
  const origin = new URL(url!);
  if (origin.hostname !== '127.0.0.1' || origin.protocol !== 'http:') throw new Error('Real acceptance requires a loopback-only HTTP origin');
  const foreign: string[] = [];
  await page.route('**/*', async route => {
    const target = new URL(route.request().url());
    if (target.origin === origin.origin) return route.continue();
    foreign.push(target.hostname);
    await route.abort();
  });
  await page.goto(origin.href);
  await expect(page.getByRole('heading', { name: 'SubtitleHub 首次初始化' })).toBeVisible();
  await page.locator('#setup-code').fill(code!);
  await page.locator('#setup-password').fill(fixturePassword);
  await page.locator('#setup-confirmation').fill(fixturePassword);
  await page.getByRole('button', { name: '初始化管理员' }).click();
  const password = page.locator('#admin-password');
  await expect(password).toBeVisible();
  await password.fill(fixturePassword);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  const navigation = page.getByRole('navigation', { name: '主要导航' });
  await expect(navigation).toBeVisible();

  const other = await browser.newContext();
  try {
    const session = await other.request.post(new URL('/api/auth/login', origin).href, {
      headers: { Origin: origin.origin }, data: { password: fixturePassword }
    });
    expect(session.ok()).toBe(true);
    await navigation.getByRole('button', { name: '服务设置' }).click();
    await expect(page.getByRole('heading', { name: '字幕源管理与顺序' })).toBeVisible();
    await page.getByRole('tablist', { name: '设置分类' }).getByRole('tab', { name: '账户与安全' }).click();
    await page.getByRole('button', { name: '修改密码' }).click();
    await page.locator('#change-current-password').fill(fixturePassword);
    await page.locator('#change-new-password').fill(fixtureNewPassword);
    await page.locator('#change-confirm-password').fill(fixtureNewPassword);
    await page.getByRole('button', { name: '确认修改' }).click();
    await expect(password).toBeVisible();
    const revoked = await other.request.get(new URL('/api/admin/config', origin).href);
    expect(revoked.status()).toBe(401);
    await password.fill(fixtureNewPassword);
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await expect(navigation).toBeVisible();
    const missingCSRF = await page.request.post(new URL('/api/auth/logout', origin).href, {
      headers: { Origin: origin.origin }
    });
    expect(missingCSRF.status()).toBe(403);
    await page.getByRole('button', { name: '管理员账户', exact: true }).click();
    await page.getByRole('dialog', { name: '管理员账户' }).getByRole('button', { name: '退出登录' }).click();
    await expect(password).toBeVisible();
    expect((await page.request.get(new URL('/api/admin/config', origin).href)).status()).toBe(401);
    expect(foreign).toEqual([]);
  } finally {
    await other.close();
  }
});
