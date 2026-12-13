const { test, expect } = require("@playwright/test");
const { settlePage, openStudioOptions, assertNoViewportOverflow, chooseWorkflow, closeStudioOptions } = require("./helpers.cjs");

test("Krea2 · Выбор маски: независимые Detailer A и B в полном Ultra", async ({ page }) => {
  // Use the real bind(), catalog and styles without a preview server or generation backend.
  await page.route('**/*', route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/') return route.fulfill({ contentType: 'text/html', body: `
      <!doctype html><html lang="ru" data-theme="dark"><meta charset="utf-8">
      <main><form style="max-width: 440px">
        <select hidden name="krea_pro_upscaler"><option value="none"></option></select>
        <span data-krea-upscale-notice hidden></span>
        <input type="hidden" name="krea_pro_settings">
        <dialog class="studio-settings" open>
          <header></header><div></div>
          <div class="studio-settings-body">
            <div class="effect-toolbar"><select data-effect-group></select><button type="button" data-effects-active><b></b></button></div>
            <div data-krea-pro-controls></div>
          </div>
        </dialog>
      </form></main></html>` });
    if (path === '/static/krea-pro-options.json' || path.startsWith('/static/fonts/')) {
      return route.fulfill({ path: require.resolve('../../internal/gateway' + path) });
    }
    return route.abort();
  });
  await page.goto('http://krea.test/');
  for (const file of ['theme', 'style', 'controls', 'studio']) {
    await page.addStyleTag({ path: require.resolve(`../../internal/gateway/static/${file}.css`) });
  }
  await page.addScriptTag({ path: require.resolve('../../internal/gateway/static/generation-krea-pro.js') });
  await page.evaluate(() => {
    window.detailers = window.AIGatewayGeneration.kreaPro.bind({ form: document.forms[0] });
  });
  const settings = page.locator('[name=krea_pro_settings]');
  const field = (id, name) => page.locator(`[data-krea-pro-node="${id}"][data-krea-pro-field="${name}"]`);
  const edit = id => page.locator(`[aria-controls="effect-fields-${id}"]`);
  const enable = id => page.locator(`[data-krea-pro-toggle="${id}"]`);
  const a = '4163', b = '4165';
  for (const id of [a, b]) {
    await expect(enable(id)).not.toBeChecked();
    await expect(edit(id)).toContainText('YOLO · собственная маска');
    await edit(id).click();
    const source = field(id, 'source');
    await expect(source).toBeDisabled();
    await expect(source).toHaveAccessibleDescription(/Включите Detailer .*SAM 3.1 по тексту/);
    await enable(id).check();
    await expect(source.locator('option')).toHaveCount(4);
    await expect(source).toHaveValue('YOLO native mask');
    await expect(field(id, 'labels')).toHaveValue('all');
    await expect(field(id, 'target')).toBeHidden();
    await expect(field(id, 'detail_prompt')).toHaveAccessibleName(/Промт перерисовки/);
  }
  await field(b, 'source').selectOption('SAM 3.1 text');
  await expect(edit(b)).toHaveText('Detailer B · SAM 3.1 по тексту');
  await expect(field(b, 'labels')).toBeHidden();
  await expect(field(b, 'yolo')).toBeDisabled();
  await expect(field(b, 'target')).toHaveAccessibleName(/Что выделить.*обязательно/);
  await field(b, 'target').fill(' , ');
  expect(await field(b, 'target').evaluate(el => el.checkValidity())).toBe(false);
  await field(b, 'source').selectOption('YOLO native mask');
  await expect(field(b, 'target')).toBeDisabled();
  expect(await page.locator('form').evaluate(form => form.checkValidity())).toBe(true);
  await field(b, 'source').selectOption('SAM 3.1 text');
  await expect(field(b, 'target')).toHaveValue(' , ');
  await field(b, 'target').fill('чашка');
  expect(await field(b, 'target').evaluate(el => el.checkValidity())).toBe(true);
  expect(JSON.parse(await settings.inputValue()).nodes[b].target).toBe('чашка');
  await field(b, 'detail_prompt').fill('синий узор');
  await expect(field(b, 'preview_only')).toHaveAccessibleName('Только маска');
  await expect(field(b, 'preview_only')).toHaveAccessibleDescription(/последнем включённом проходе без апскейла/);
  await field(b, 'preview_only').check();
  await expect(field(b, 'target')).toBeEditable();
  await expect(field(b, 'sam_threshold')).toBeEnabled();
  for (const name of ['detail_prompt', 'denoise', 'steps', 'cfg', 'feather', 'inpaint_resolution']) {
    await expect(field(b, name)).toBeHidden();
    await expect(field(b, name)).toBeDisabled();
  }
  await assertNoViewportOverflow(page, 'SAM text, mask only');
  await edit(a).click();
  await field(a, 'labels').fill('cup');
  await field(a, 'detail_prompt').fill('белая керамика');
  await expect(field(a, 'source')).toHaveValue('YOLO native mask');
  await field(a, 'source').selectOption('YOLO + SAM 3.1');
  await expect(edit(a)).toContainText('пересечение');
  await expect(field(a, 'target')).toHaveAccessibleName(/внутри маски YOLO/);
  expect(await field(a, 'target').evaluate(el => el.checkValidity())).toBe(true);
  await expect(field(a, 'labels')).toHaveValue('cup');
  await field(a, 'target').fill('ручка');
  await assertNoViewportOverflow(page, 'YOLO + SAM intersection');
  const saved = await settings.inputValue();
  expect(JSON.parse(saved).nodes).toMatchObject({
    [a]: { labels: 'cup', source: 'YOLO + SAM 3.1', target: 'ручка', detail_prompt: 'белая керамика' },
    [b]: { source: 'SAM 3.1 text', target: 'чашка', detail_prompt: 'синий узор', preview_only: true },
  });
  await field(a, 'source').selectOption('External mask');
  await expect(field(a, 'source')).toHaveAccessibleDescription(/Изменить область.*Фото 2/);
  await expect(field(a, 'target')).toBeHidden();
  await expect(field(a, 'labels')).toBeHidden();
  await expect(field(a, 'detail_prompt')).toBeEditable();
  await field(a, 'source').selectOption('YOLO + SAM 3.1');
  await expect(field(a, 'target')).toHaveValue('ручка');
  await settings.evaluate((input, value) => {
    input.value = '{}'; window.detailers.sync();
    input.value = value; window.detailers.sync();
  }, saved);
  await expect(field(a, 'labels')).toHaveValue('cup');
  await expect(field(a, 'target')).toHaveValue('ручка');
  await expect(field(a, 'preview_only')).not.toBeChecked();
  await edit(b).click();
  await expect(field(b, 'target')).toHaveValue('чашка');
  await expect(field(b, 'preview_only')).toBeChecked();
  await field(b, 'preview_only').uncheck();
  await expect(field(b, 'detail_prompt')).toHaveValue('синий узор');
  await expect(field(b, 'detail_prompt')).toBeEditable();
  await expect(field(b, 'source')).toHaveValue('SAM 3.1 text');
});

test("Quick Pro defaults to native and only offers the ready Relay scale", async ({ page }) => {
  await page.goto('/generate?draft=none');
  await settlePage(page);
  await chooseWorkflow(page, 'krea2-pro');
  const selector = page.locator('[name="krea_pro_upscaler"]');
  await openStudioOptions(page, 'processing');
  await expect(selector).toHaveValue('none');
  await expect(page.locator('[name="krea_pro_upscale"], [data-krea-pro-node="4046"], option[value="vosr"]')).toHaveCount(0);
  await selector.selectOption('relay');
  const scale = page.locator('[name="krea_pro_relay_scale"]');
  await expect(scale).toBeEnabled();
  await expect(scale.locator('option')).toHaveText(['2×']);
  await selector.selectOption('none');
  await expect(scale).toBeDisabled();
  await assertNoViewportOverflow(page, 'Krea2 no-upscale setting');
});

test("Quick Pro restores a legacy draft without silently choosing native", async ({ page }) => {
  await page.route('**/generate/draft', route => route.fulfill({json:{draft:{revision:1,assets:[],values:{
    template_id:'text-to-image',generation_workflow:'krea2-pro',model:'krea2:turbo',positive_prompt:'draft fixture',
    krea_pro_upscale:'2',krea_pro_settings:'{"enabled":{"4046":true},"nodes":{"4046":{}}}'
  }}}}));
  await page.goto('/preview/generate');
  await settlePage(page);
  const selector = page.locator('[name="krea_pro_upscaler"]');
  await openStudioOptions(page, 'processing');
  await expect(selector).toHaveValue('choose');
  await expect(page.locator('[data-krea-upscale-notice]')).toBeVisible();
  expect(await selector.evaluate(el => el.checkValidity())).toBe(false);
  await selector.selectOption('none');
  expect(await selector.evaluate(el => el.checkValidity())).toBe(true);
  await expect(page.locator('[name="krea_pro_settings"]')).not.toHaveValue(/4046/);
});

test("Ultra is separate, preserves native resolution and restores the normal workflow", async ({ page }) => {
  await page.goto("/generate?draft=none");
  await settlePage(page);
  await chooseWorkflow(page, "krea2-ultra");
  await expect(page.locator("#generation-model")).toHaveValue("krea2:turbo");
  await openStudioOptions(page, "sampling");
  await expect(page.locator('#generation-steps')).toHaveValue("10");
  await expect(page.locator('#generation-cfg')).toHaveValue("2");
  await openStudioOptions(page, "processing");
  await expect(page.locator(".krea-ultra-settings")).toBeVisible();
  await expect(page.locator('[name="krea_ultra_speed_boost"]')).not.toBeChecked();
  await expect(page.locator('[name="krea_ultra_step_swap"]')).toHaveValue("6");
  await expect(page.locator(".krea-photoflow-settings")).toBeHidden();
  await expect(page.locator('[name="negative_prompt"]')).toBeEnabled();
  await assertNoViewportOverflow(page, "Krea2 Ultra settings");
  await page.screenshot({ path: test.info().outputPath("krea-ultra.png"), fullPage: true });
  await closeStudioOptions(page);
  await expect(page.locator("#studio-settings")).not.toBeVisible();
  await chooseWorkflow(page, "photoflow-krea2");
  await expect(page.locator(".krea-ultra-settings")).toBeHidden();
  await expect(page.locator('[name="krea_ultra_step_swap"]')).toBeDisabled();
  await expect(page.locator('[name="negative_prompt"]')).toBeDisabled();
});

test("Full Ultra accepts fractional skin settings without rounding or step errors", async ({ page }) => {
  await page.goto("/generate?draft=none");
  await settlePage(page);
  await chooseWorkflow(page, "krea2-pro");
  await openStudioOptions(page, "processing");
  const controls = page.locator('[data-krea-pro-controls]');
  const skinToggle = controls.locator('[data-krea-pro-toggle="4096"]');
  await page.locator('[data-effect-group]').selectOption({label:'Кожа'});
  await skinToggle.check();
  await controls.getByRole('button', {name:'Skin Master'}).click();
  const values = { clean: 0.2, brightness: 0.05, rosy: 0.03, even_skin: 0.05, pores: 1.2, skin_match: 1, saturation: -0.05 };
  for (const [name, value] of Object.entries(values)) {
    const input = controls.locator(`[data-krea-pro-node="4096"][data-krea-pro-field="${name}"]`);
    await expect(input).toHaveAttribute('step', 'any');
    await expect(input).toHaveAttribute('inputmode', 'decimal');
    await expect(input).toHaveValue(String(value));
    expect(await input.evaluate(element => element.checkValidity())).toBe(true);
    await input.fill(String(value));
    await input.dispatchEvent('change');
  }
  const clean = controls.locator('[data-krea-pro-node="4096"][data-krea-pro-field="clean"]');
  await clean.fill('0.223');
  await clean.press('Tab');
  await expect.poll(() => page.locator('[name="krea_pro_settings"]').inputValue().then(JSON.parse)).toMatchObject({ nodes: { '4096': { ...values, clean: 0.223 } } });
  await clean.fill('1.01');
  expect(await clean.evaluate(element => element.validity.rangeOverflow)).toBe(true);
  await clean.fill('');
  expect(await clean.evaluate(element => element.validity.valueMissing)).toBe(true);
  await clean.fill('0.22');
  await clean.press('Tab');
  await assertNoViewportOverflow(page, 'Ultra fractional skin settings');
  await clean.scrollIntoViewIfNeeded();
  await page.locator('#studio-settings').screenshot({ path: test.info().outputPath('ultra-skin-fractions.png') });
});

test("Every numeric Full Ultra default is valid, including enabled optional effects", async ({ page }) => {
  await page.goto("/generate?draft=none");
  await settlePage(page);
  await chooseWorkflow(page, "krea2-pro");
  await openStudioOptions(page, "processing");
  const controls = page.locator('[data-krea-pro-controls]');
  await expect(controls.locator('[data-krea-pro-toggle="4096"]')).toHaveCount(1);
  await page.locator('[name="krea_pro_upscaler"]').selectOption('relay');
  await controls.evaluate(element => {
    for (const toggle of element.querySelectorAll('[data-krea-pro-toggle]')) {
      if (!toggle.checked) { toggle.checked = true; toggle.dispatchEvent(new Event('change', { bubbles: true })); }
    }
    for (const source of element.querySelectorAll('[data-krea-pro-field="source"]')) {
      if (!Array.from(source.options || []).some(item => item.value === 'YOLO + SAM 3.1')) continue;
      source.value = 'YOLO + SAM 3.1';
      source.dispatchEvent(new Event('change', { bubbles: true }));
    }
  });
  const numeric = controls.locator('input[type="number"]');
  expect(await numeric.count()).toBeGreaterThan(100);
  const invalid = await numeric.evaluateAll(inputs => inputs.filter(input => input.disabled || !input.checkValidity()).map(input => ({
    node: input.dataset.kreaProNode, field: input.dataset.kreaProField, value: input.value, step: input.step, disabled: input.disabled,
  })));
  expect(invalid).toEqual([]);
  const fontSize = controls.locator('[data-krea-pro-node="3622"][data-krea-pro-field="font_size"]');
  await page.locator('[data-effect-group]').selectOption({label:'Кадр и подпись'});
  await controls.getByRole('button', {name:'Подпись', exact:true}).click();
  await fontSize.fill('64.5');
  expect(await fontSize.evaluate(input => input.validity.stepMismatch)).toBe(true);
});
