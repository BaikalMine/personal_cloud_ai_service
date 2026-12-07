const { test, expect } = require('@playwright/test');
const { settlePage, assertNoViewportOverflow } = require('./helpers.cjs');
test('late unresolved response cannot overwrite the selected registry view', async ({page}) => {
 await page.addInitScript(() => {
  const original = window.fetch.bind(window);
  window.fetch = async (...args) => {
   const response = await original(...args);
   if (!String(args[0]).includes('/unresolved-inputs')) return response;
   const body = await response.text();
   window.unresolvedHeld = true;
   await new Promise(resolve => {window.releaseUnresolved = resolve;});
   return new Response(body, {status:response.status,headers:response.headers});
  };
 });
 await page.goto('/preview/storage?view=comfy&mode=unresolved');
 await expect.poll(() => page.evaluate(() => Boolean(window.unresolvedHeld))).toBe(true);
 await page.locator('[data-storage-mode="records"]').click();
 await expect(page.locator('[data-storage-list]')).toContainText('portrait_soft-window-light_0042.png');
 await page.evaluate(async () => {
  window.releaseUnresolved();
  await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
 });
 await expect(page.locator('[data-storage-mode="records"]')).toHaveAttribute('aria-pressed','true');
 await expect(page.locator('[data-storage-list]')).toContainText('portrait_soft-window-light_0042.png');
 await expect(page.locator('[data-storage-list]')).not.toContainText('source-after-deleted-job.png');
});
test('bundled unresolved preview renders in light theme without request mocks', async ({page}, info) => {
 await page.addInitScript(() => localStorage.setItem('ai_gateway_theme','light'));
 await page.goto('/preview/storage?view=comfy&mode=unresolved');
 await settlePage(page);
 await expect(page.locator('[data-storage-list]')).toContainText('reference-window-light.png');
 await expect(page.locator('[data-storage-list]')).toContainText('source-after-deleted-job.png');
 await expect(page.locator('[data-storage-next]')).toBeDisabled();
 await expect(page.locator('[data-storage-selection]')).toBeHidden();
 await assertNoViewportOverflow(page,'bundled unresolved preview');
 await page.screenshot({path:info.outputPath('unresolved-light.jpg'),type:'jpeg',quality:70});
});
test('unresolved inputs remain read-only with exact identity and recoverable loading', async ({ page }, info) => {
 let failed = false;
 const item = { id:'input-1',user_id:'9007199254740993',job_id:null,filename:'source.png',subfolder:'private',size_bytes:42,sha256:'a'.repeat(64),state:'reserved',created_at:'2026-09-15T12:00:00Z',can_cleanup:false };
 await page.route('**/admin/storage/comfy/unresolved-inputs?**', route => {
  if(failed) return route.fulfill({status:503,json:{error:'registry_unavailable'}});
  const next = new URL(route.request().url()).searchParams.has('after');
  return route.fulfill({json:{scope:'unresolved_input_registry',items:next?[]:[item],next_after:next?'':'input-1'}});
 });
 await page.goto('/preview/storage?view=comfy&mode=unresolved');
 await settlePage(page);
 await expect(page.locator('[data-storage-list]')).toContainText('9007199254740993');
 await expect(page.locator('[data-storage-list] input[type=checkbox]')).toHaveCount(0);
 await expect(page.locator('[data-storage-selection]')).toBeHidden();
 await page.getByRole('button',{name:'Сведения: source.png',exact:true}).click();
 await expect(page.locator('[data-storage-detail]')).toContainText('Задание удалено');
 await expect(page.locator('[data-storage-detail]')).toContainText('Заблокирована до сверки загрузки');
 await page.keyboard.press('Escape');
 await page.locator('[data-storage-next]').click();
 await expect(page.locator('[data-storage-list]')).toContainText('Неподтверждённых загрузок нет');
 await page.locator('[data-storage-prev]').click();
 await expect(page.locator('[data-storage-list]')).toContainText('source.png');
 failed=true;await page.locator('[data-storage-refresh]').click();
 await expect(page.locator('[data-storage-list]')).toContainText('Данные не загружены');
 failed=false;await page.locator('[data-storage-refresh]').click();
 await expect(page.locator('[data-storage-list]')).toContainText('source.png');
 await assertNoViewportOverflow(page,'unresolved inputs');
 await page.screenshot({path:info.outputPath('unresolved.jpg'),type:'jpeg',quality:70});
});
