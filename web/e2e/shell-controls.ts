import type { Page } from '@playwright/test';

export async function chooseTheme(page: Page, label: '浅色' | '深色' | '跟随系统') {
  await page.getByRole('button', { name: /切换主题/ }).click();
  await page.getByRole('dialog', { name: '主题' }).getByRole('button', { name: label, exact: true }).click();
}

export async function openViewPreferences(page: Page) {
  await page.getByRole('button', { name: '管理员账户', exact: true }).click();
  await page.getByRole('button', { name: '界面偏好' }).click();
  return page.getByRole('dialog', { name: '界面偏好' });
}
