const { test, expect } = require('@playwright/test');
const { settlePage, assertNoViewportOverflow } = require('./helpers.cjs');
const path = require('node:path');

test('checkpoint saving is clearly unavailable and is not submitted', async ({ page }) => {
  await page.goto('/preview/lora-training?new=1');
  await settlePage(page);
  await page.locator('[data-training-step="training"]').click();
  const option = page.locator('[data-checkpoint-option]');
  const checkbox = option.getByRole('checkbox', { name: 'Сохранять' });
  await expect(option).toBeVisible();
  await expect(checkbox).toBeDisabled();
  await expect(checkbox).not.toBeChecked();
  await expect(option.locator('#checkpoint-unavailable')).toBeVisible();
  expect(await checkbox.getAttribute('name')).toBeNull();
  await assertNoViewportOverflow(page, 'checkpoint option');
});

test('checkpoint scenes share seeds and preserve the original single prompt', async ({ page }) => {
  await page.route('**/preview/lora-training?*', async route => {
    const response = await route.fetch();
    const body = (await response.text()).replace('data-checkpoint-protocol=""', 'data-checkpoint-protocol="1" data-checkpoint-comparison');
    await route.fulfill({ response, body });
  });
  let calls = 0, datasetURL, savedCases;
  page.on('request', request => {
    if (request.method() === 'POST' && /\/api\/lora-datasets\/[^/]+\/save$/.test(request.url())) {
      datasetURL = request.url().slice(0, -'/save'.length);
      savedCases = request.postDataJSON().manifest.settings.checkpoint_cases;
    }
  });
  await page.route('**/generate/prompt-assistant', async route => {
    const fields = new URLSearchParams(route.request().postData());
    expect(fields.get('generation_workflow')).toBe('photoflow-krea2');
    expect(fields.get('prompt')).toContain('fixture_portrait');
    expect(fields.get('prompt')).toContain('Портрет у окна');
    calls++;
    await new Promise(resolve => setTimeout(resolve, 400));
    await route.fulfill({ json: { prompt: 'fixture_portrait, a portrait beside a blue umbrella.' } });
  });
  await page.goto('/preview/lora-training?new=1');
  await settlePage(page);
  await page.locator('[data-training-step="training"]').click();
  await page.locator('[name="trigger_word"]').evaluate(input => { input.value = 'fixture_portrait'; });
  await page.locator('[data-training-save-checkpoints]').check();
  const controls = page.locator('[data-checkpoint-cases]');
  await controls.locator('summary').click();
  const draft = controls.getByRole('textbox', { name: 'Что должно быть на тестовом кадре' });
  await expect(draft).toBeEditable();
  await draft.fill('Портрет у окна');
  await controls.getByRole('button', { name: 'Составить промпт' }).click();
  await expect(controls.getByText('Промпт-ассистент готовит общий промпт…')).toBeVisible();
  const prompt = controls.locator('[data-checkpoint-prompt]');
  await expect(prompt).toHaveCount(1);
  await expect(prompt).toHaveValue('fixture_portrait, a portrait beside a blue umbrella.');
  await expect(prompt).toBeEditable();
  await expect(controls.locator('[data-checkpoint-seed]')).toHaveCount(4);
  await prompt.fill((await prompt.inputValue()) + '\nStudio in evening light.');
  await expect(controls.locator('[data-checkpoint-cases-status]')).toContainText('Слишком много пар');
  await controls.locator('[data-checkpoint-seed]').nth(3).fill('');
  await controls.locator('[data-checkpoint-seed]').nth(2).fill('');
  expect(calls).toBe(1);
  await expect(page.locator('[data-lora-submit]')).toBeDisabled();
  await expect(page.locator('[data-training-blocked]')).toContainText('Загрузите или сохраните кадр');
  await page.getByRole('button', { name: 'Выбрать эталон' }).click();
  await expect(page.locator('[data-lora-dropzone]')).toBeVisible();
  await page.locator('[data-lora-images]').setInputFiles(path.join(__dirname, '../../docs/frontend/prototype/assets/portrait.jpg'));
  await expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved');
  await page.locator('[data-training-step="training"]').click();
  await page.getByRole('button', { name: 'Выбрать эталон' }).click();
  await expect(controls.getByRole('combobox', { name: 'Кадр для эталона' })).toBeVisible();
  await controls.getByRole('button', { name: 'Сделать эталоном' }).click();
  await expect(page.getByRole('button', { name: 'Выбрать эталон' })).toBeHidden();
  await expect(page.locator('[data-training-blocked]')).not.toContainText('как эталон');
  await expect(page.locator('[data-lora-image-size]')).toContainText('Эталоны: 1');
  const matrix = ['fixture_portrait, a portrait beside a blue umbrella.', 'Studio in evening light.']
    .flatMap(prompt => ['42', '43'].map(seed => ({ prompt, seed })));
  await expect.poll(() => savedCases).toEqual(matrix);
  await expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved');

  const legacy = [matrix[3], matrix[0]];
  await page.route(datasetURL, async route => {
    const response = await route.fetch();
    const view = await response.json();
    view.manifest.settings.checkpoint_cases = legacy;
    await route.fulfill({ response, json: view });
  });
  await page.goto('/preview/lora-training?dataset=' + datasetURL.split('/').pop());
  await page.locator('[data-training-step="training"]').click();
  await expect(controls.locator('[data-checkpoint-legacy]')).toContainText('Сохранены отдельные пары');
  await page.locator('[data-training-step-count]').fill('725');
  await expect.poll(() => savedCases).toEqual(legacy);
});

test('completed jobs show verified and missing checkpoints separately', async ({ page }) => {
  await page.route('**/api/lora-training/checkpoint-versions/lora-preview-complete', route => route.fulfill({
    json: { job_id: 'lora-preview-complete', versions: [{ step: 1402, state: 'missing' }, { step: 701, state: 'verified' }] },
  }));
  await page.goto('/preview/lora-training?run=lora-preview-complete');
  const panel = page.locator('[data-checkpoint-versions]');
  await expect(panel).toBeVisible();
  await expect(panel.getByRole('listitem')).toHaveText(['Шаг 701Файл проверен', 'Шаг 1402Файл не найден']);
});

test('automatic results show visual likeness separately from prompt adherence', async ({ page }) => {
  await page.route('**/api/lora-training/auto-results/lora-preview-complete', route => route.fulfill({
    json: { job_id: 'lora-preview-complete', models: [
      { model: 'fixture-model', name: 'Тестовая модель', state: 'available', assessment_state: 'needs_review',
        face_similarity: 'Форма лица близка к эталону.', prompt_adherence: 'Запрошенный профиль не получился.' },
    ] },
  }));
  await page.goto('/preview/lora-training?run=lora-preview-complete');
  const axes = page.locator('.lora-auto-results-axes');
  await expect(axes.locator('dt')).toHaveText(['Сходство лица', 'Следование промпту']);
  await expect(axes.locator('dd')).toHaveText(['Форма лица близка к эталону.', 'Запрошенный профиль не получился.']);
});

test('checkpoint comparison keeps both observations separate for every saved version', async ({ page }) => {
  await page.route('**/api/lora-training/checkpoint-versions/lora-preview-complete', route => route.fulfill({
    json: { job_id: 'lora-preview-complete', versions: [{ step: 26, state: 'verified' }], comparison: {
      state: 'completed', items: [
        { case: 1, step: 26, seed: '42', face_similarity: 'Близкая форма лица.', prompt_adherence: 'Нет синего зонта.' },
        { case: 1, step: 100, seed: '42', final: true, face_similarity: 'Изменилась линия подбородка.', prompt_adherence: 'Синий зонт на месте.' },
        { case: 2, step: 26, seed: '43', face_similarity: 'Лицо видно частично.', prompt_adherence: 'Фон соответствует.' },
        { case: 2, step: 100, seed: '43', final: true, face_similarity: 'Лицо не видно.', prompt_adherence: 'Фон не соответствует.' },
      ],
    } },
  }));
  await page.goto('/preview/lora-training?run=lora-preview-complete');
  const comparison = page.locator('[data-checkpoint-assessments]');
  const first = comparison.locator('details').first();
  await expect(first.locator('summary')).toHaveText('Тест 1 · сид 42');
  await expect(first.locator('dt')).toHaveText(['Сходство лица', 'Следование промпту', 'Сходство лица', 'Следование промпту']);
  await expect(first.locator('dd')).toHaveText(['Близкая форма лица.', 'Нет синего зонта.', 'Изменилась линия подбородка.', 'Синий зонт на месте.']);
  await comparison.getByText('Тест 2 · сид 43', { exact: true }).click();
  await expect(comparison.getByText('Фон не соответствует.')).toBeVisible();
  await assertNoViewportOverflow(page, 'checkpoint comparison');
});

test('checkpoint frames remain visible without text assessment', async ({ page }) => {
  await page.route('**/api/lora-training/checkpoint-versions/lora-preview-complete', route => route.fulfill({
    json: { job_id: 'lora-preview-complete', versions: [{ step: 26, state: 'verified' }],
      frame_total: 4, final_step: 100, frames: [{ case: 1, step: 26, seed: '42' }, { case: 1, step: 100, seed: '42' }],
      comparison: { state: 'failed' } },
  }));
  await page.route('**/checkpoint-versions/lora-preview-complete/frames/**', route => route.fulfill({
    contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="768" height="768"/>',
  }));
  await page.goto('/preview/lora-training?run=lora-preview-complete');
  const panel = page.locator('[data-checkpoint-assessments]');
  await expect(panel.getByText('Тестовые кадры: 2 из 4')).toBeVisible();
  await expect(panel.getByRole('img', { name: 'Тест 1 · Итоговая LoRA · 100' })).toBeVisible();
  await expect(panel.getByRole('link', { name: 'Тест 1 · Шаг 26' })).toHaveAttribute('href', /\/frames\/1\/26$/);
  await expect(panel.getByText('Сравнение не завершилось.', { exact: false })).toBeVisible();
  await assertNoViewportOverflow(page, 'checkpoint frames');
});

test('in-progress comparison shows frames before training job completes', async ({ page }) => {
  await page.route('**/api/lora-training/jobs/lora-preview-running', route => route.fulfill({
    json: { id: 'lora-preview-running', state: 'running', stage: 'Сравниваем версии LoRA',
      progress: 94, name: 'Проверка LoRA', message: 'Тестовые кадры: 1 из 4.' },
  }));
  await page.route('**/api/lora-training/checkpoint-versions/lora-preview-running', route => route.fulfill({
    json: { job_id: 'lora-preview-running', versions: [{ step: 26, state: 'unavailable' }],
      frame_total: 4, final_step: 100, frames: [{ case: 1, step: 26, seed: '42' }] },
  }));
  await page.route('**/checkpoint-versions/lora-preview-running/frames/**', route => route.fulfill({
    contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="768" height="768"/>',
  }));
  await page.goto('/preview/lora-training?run=lora-preview-running');
  const panel = page.locator('[data-checkpoint-assessments]');
  await expect(panel.getByText('Тестовые кадры: 1 из 4')).toBeVisible();
  await expect(panel.getByRole('img', { name: 'Тест 1 · Шаг 26' })).toBeVisible();
});

test('saved versions build a read-only comparison plan with matched seeds', async ({ page }) => {
  const id = 'lora-preview-complete';
  let planRequests = 0, dispatchRequests = 0;
  let changed = false;
  await page.route('**/api/lora-training/checkpoint-versions/' + id, route => route.fulfill({
    json: { job_id: id, versions: [
      { step: 701, state: 'verified' },
      { step: 1402, state: changed ? 'changed' : 'verified' },
      { step: 2103, state: 'missing' },
    ] },
  }));
  await page.route('**/api/lora-training/version-comparison-preview/' + id, async route => {
    planRequests++;
    const form = new URLSearchParams(route.request().postData());
    expect(route.request().method()).toBe('POST');
    expect(form.get('csrf')).toBeTruthy();
    expect(form.getAll('version_id')).toEqual(['step701', 'step1402']);
    const cases = form.getAll('prompt').map((prompt, index) => ({ prompt, seed: form.getAll('seed')[index] }));
    expect(cases).toEqual([{ prompt: 'Window light', seed: '42' }, { prompt: 'Evening studio', seed: '43' }]);
    const version_ids = form.getAll('version_id');
    const members = cases.flatMap((_, case_index) => [
      { case_index, baseline: true },
      ...version_ids.map(version_id => ({ case_index, version_id, baseline: false })),
    ]);
    await route.fulfill({ json: { mode: 'preview_only', plan: { version: 1, cases, version_ids, weight: '1' }, members, count: members.length } });
  });
  page.on('request', request => {
    if (request.method() === 'POST' && /\/enqueue(?:\?|$)|\/generate(?:\?|$)/.test(request.url())) dispatchRequests++;
  });
  await page.goto('/preview/lora-training?run=' + id);
  const planner = page.locator('[data-version-plan]');
  await planner.locator('summary').click();
  await planner.getByRole('checkbox', { name: 'Шаг 701', exact: true }).check();
  await planner.getByRole('checkbox', { name: 'Шаг 1402', exact: true }).check();
  await expect(planner.getByRole('checkbox', { name: 'Шаг 2103' })).toHaveCount(0);
  await planner.getByLabel('Сцены, по одной на строку').fill('Window light\nEvening studio');
  await planner.getByRole('button', { name: 'Проверить план' }).click();
  await expect(planner.getByRole('status')).toContainText('по одному сиду на сцену');
  expect(planRequests).toBe(0);
  await planner.getByLabel('Сиды по порядку, через запятую').fill('42, 43');
  await planner.getByRole('button', { name: 'Проверить план' }).click();
  await expect(planner.getByRole('status')).toContainText('Кадров в плане: 6. Ни одно задание не запущено.');
  await expect(planner.getByRole('heading', { name: 'Сцена 2 · сид 43' })).toBeVisible();
  expect(planRequests).toBe(1);
  expect(dispatchRequests).toBe(0);
  changed = true;
  await page.locator('[data-checkpoint-refresh]').click();
  await expect(planner).toBeHidden();
  await expect(planner.locator('[data-version-plan-output]')).toBeEmpty();
});
