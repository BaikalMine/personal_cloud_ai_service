const { test, expect } = require('@playwright/test');
const path = require('node:path');
const { assertNoViewportOverflow } = require('./helpers.cjs');

test('completed training clears the previous running log', async ({ page }) => {
  const run = 'training-log-regression';
  let completed = false;
  let requests = 0;
  await page.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.pathname === '/training') {
      return route.fulfill({ contentType: 'text/html', body: '<main data-lora-training-page><p data-training-connection hidden></p><div data-lora-job-list><p>Empty</p></div></main>' });
    }
    if (url.pathname === `/api/lora-training/jobs/${run}`) {
      requests++;
      const job = {
        id: run, name: 'Training', family_label: 'Krea2', base_model: 'base.safetensors',
        state: completed ? 'completed' : 'running', state_label: completed ? 'Готово' : 'Выполняется',
        progress: completed ? 100 : 57, stage: 'Обучение', sample_count: 5, resolution: 768,
        concept_label: 'Объект', preset_label: 'Основной', max_train_steps: 1600,
        created_at: 1788768000000,
      };
      if (!completed) job.log_tail = ['steps: 32% |### | 514/1600 [00:10<00:20]'];
      return route.fulfill({ json: job });
    }
    return route.abort();
  });

  await page.goto(`http://training.test/training?run=${run}`);
  await page.addScriptTag({ path: path.join(__dirname, '../../internal/gateway/static/lora-training.js') });
  const card = page.locator('[data-lora-job]');
  const logWrap = card.locator('[data-job-log-wrap]');
  const log = card.locator('[data-job-log]');
  await expect(card).toHaveAttribute('data-job-state', 'running');
  await expect(logWrap).toBeVisible();
  await logWrap.locator('summary').click();
  await expect(log).toBeVisible();
  await expect(log).toContainText('514/1600');

  completed = true;
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(card).toHaveAttribute('data-job-state', 'completed');
  await expect(logWrap).toBeHidden();
  await expect(log).toBeEmpty();
  expect(requests).toBeGreaterThanOrEqual(2);
});

test('training telemetry survives stage changes without mistaking frames for optimizer steps', async ({ page }, testInfo) => {
  const run = 'training-telemetry';
  const frameRoot = `/api/lora-training/checkpoint-versions/${run}/frames`;
  const frameURL = `${frameRoot}/2/250`;
  const testFrame = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 160" width="160" height="160"><rect width="160" height="160" fill="#223b37"/><path d="M0 136l52-65 35 32 34-55 39 58v54H0Z" fill="#508e81"/><circle cx="41" cy="42" r="18" fill="#efd193"/></svg>';
  let stage = 'training';
  let observed = new Date().toISOString();
  const base = Date.now();
  const at = seconds => new Date(base + seconds * 1000).toISOString();
  const phase = (key, start, end, done, total, result = 'completed') => ({
    key, started_at: at(start), activity_at: at(end ?? -2),
    ...(end == null ? {} : { finished_at: at(end), outcome: result }), done, total,
  });
  await page.route(`**${frameRoot}/**`, route => route.fulfill({ contentType: 'image/svg+xml', body: testFrame }));
  await page.route(`**/api/lora-training/jobs/${run}`, async route => {
      const job = {
        id: run, name: 'Training', family_label: 'Krea2', base_model: 'base.safetensors',
        state_label: 'Выполняется', state: 'running', stage: 'Обучаем LoRA',
        progress: 58, sample_count: 5, resolution: 768, concept_label: 'Объект',
        preset_label: 'Основной', max_train_steps: 1000, created_at: 1788768000000,
        network_rank: 32, network_alpha: 32, learning_rate: 0.0001, training_seed: '42',
        training_run: {
          comparison_planned: true, epoch: 4, epochs: 10,
          phases: [phase('prepare', -3500, -3480), phase('images', -3480, -3430, 5, 5), phase('captions', -3430, -3400, 5, 5),
            phase('train', -3400, stage === 'training' ? null : -600, stage === 'training' ? 370 : 1000, 1000)],
        },
        training_telemetry: {
          step: 370, total_steps: 1000, seconds_per_step: 3.2, average_loss: 0.42, observed_at: observed,
          loss_history: [{ step: 1, loss: 0.7 }, { step: 40, loss: 0.59 }, { step: 90, loss: 0.66 },
            { step: 160, loss: 0.46 }, { step: 250, loss: 0.5 }, { step: 300, loss: 0.39 }, { step: 370, loss: 0.42 }],
        },
      };
      if (stage === 'training') Object.assign(job, { training_step: 370, training_total_steps: 1000 });
      else {
        job.training_telemetry.step = 1000;
        job.training_telemetry.average_loss = 0.22;
        job.training_telemetry.loss_history.push({ step: 550, loss: 0.31 }, { step: 800, loss: 0.27 }, { step: 1000, loss: 0.22 });
        job.training_run.phases.push(phase('verify', -600, -585), phase('render', -585, stage === 'completed' ? -40 : null, 3, 8));
        Object.assign(job, {
          stage: 'Сравниваем версии LoRA', progress: 94,
          training_comparison: {
            live: true, completed: 3, total: 8, active_step: 750, last_step: 500, preview_url: `${frameRoot}/1/500`,
            frames: [
              { case: 1, step: 250, url: `${frameRoot}/1/250` }, { case: 2, step: 250, url: frameURL },
              { case: 1, step: 500, url: `${frameRoot}/1/500` },
            ],
          },
        });
        if (stage === 'completed') {
          job.training_run.phases.find(entry => entry.key === 'train').done = 970;
          job.training_telemetry.step = 970;
          job.training_telemetry.loss_history.at(-1).step = 970;
          job.training_run.phases.at(-1).done = 8;
          job.training_run.phases.push(phase('review', -40, -10, undefined, undefined, 'failed'), phase('publish', -10, -1));
          Object.assign(job, { state: 'completed', state_label: 'Готово', progress: 100, stage: 'Готово' });
        }
      }
    return route.fulfill({ json: job });
  });

  await page.goto(`/preview/lora-training?run=${run}`);
  const card = page.locator('[data-lora-job]');
  const step = card.locator('[data-job-progress-label]');
  await expect(step).toHaveText('Шаг 370 из 1000');
  await expect(card.getByRole('progressbar', { name: 'Прогресс шагов обучения' })).toHaveAttribute('value', '37');
  const stats = card.locator('[data-job-stats]');
  await expect(stats).toContainText('До конца обучения');
  await expect(stats).toContainText('3,2 с/шаг');
  await expect(stats).toContainText('Эпоха');
  await expect(stats).toContainText('4 из 10');
  const phases = card.locator('[data-job-phases]');
  if (!await phases.evaluate(node => node.open)) await phases.locator('summary').click();
  await expect(phases.locator('[aria-current=step]')).toContainText('Обучение');
  await expect(phases.locator('li').filter({ hasText: 'Кэш изображений' })).toContainText('5/5 фото');
  await expect(card.getByRole('img', { name: /График среднего loss/ })).toBeVisible();
  const cursor = card.getByRole('slider', { name: 'Шаг на графике loss' });
  await cursor.press('Home');
  await expect(cursor).toHaveAttribute('aria-valuetext', 'Шаг 1 · 0,7');
  await cursor.press('ArrowRight');
  await expect(cursor).toHaveAttribute('aria-valuetext', 'Шаг 40 · 0,59');

  observed = new Date(Date.now() - 10 * 60 * 1000).toISOString();
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(stats).not.toContainText('До конца обучения');
  await expect(stats).toContainText('Последний шаг');
  await expect(cursor).toHaveAttribute('aria-valuetext', 'Шаг 40 · 0,59');

  stage = 'comparison';
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(step).toHaveText('Кадр 4 из 8');
  await expect(card.getByRole('progressbar', { name: 'Прогресс тестовых кадров' })).toHaveAttribute('value', '37');
  await expect(stats).toContainText('Шаг 750');
  await expect(cursor).toHaveAttribute('aria-valuetext', 'Шаг 40 · 0,59');
  await expect(phases.locator('[aria-current=step]')).toContainText('Тестовые кадры');
  const frame = card.getByRole('img', { name: 'Тестовый кадр', exact: true });
  await expect(frame).toHaveAttribute('src', `${frameRoot}/1/500`);
  await card.getByRole('combobox', { name: 'Чекпойнт', exact: true }).selectOption('250');
  await card.getByRole('combobox', { name: 'Тест', exact: true }).selectOption('2');
  await expect(frame).toHaveAttribute('src', frameURL);
  await frame.scrollIntoViewIfNeeded();
  await expect.poll(() => frame.evaluate(img => img.naturalWidth)).toBeGreaterThan(0);
  await expect(card.getByRole('img', { name: /График среднего loss/ })).toBeVisible();
  await assertNoViewportOverflow(page, 'training telemetry');
  await card.screenshot({
    path: testInfo.outputPath('training-comparison.png'),
    style: '.skip-link, .workspace-topbar, .workspace-mobile-nav { visibility: hidden !important; }',
  });

  stage = 'completed';
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(card).toHaveAttribute('data-job-state', 'completed');
  await expect(step).toHaveText('100%');
  await expect(phases.locator('li').filter({ hasText: '970/1000' })).toContainText('Замер: 970/1000 шагов');
  await expect(phases.locator('li').filter({ hasText: 'Оценка кадров' })).toContainText('Ошибка');
  await expect(phases.locator('li').filter({ hasText: 'Публикация' })).toContainText('Готово');
  await expect(card.getByRole('img', { name: /График среднего loss/ })).toBeVisible();
  await expect(frame).toHaveAttribute('src', frameURL);
});
