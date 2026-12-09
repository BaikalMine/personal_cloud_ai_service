(() => {
  'use strict';
  const page = document.querySelector('[data-lora-training-page]');
  const panel = page?.querySelector('[data-auto-verification]');
  if (!panel) return;
  const status = panel.querySelector('[data-auto-status]');
  const content = panel.querySelector('[data-auto-content]');
  const refresh = panel.querySelector('[data-auto-refresh]');
  let run = '', controller, generation = 0;
  const el = (tag, text, cls) => { const n = document.createElement(tag); if (text != null) n.textContent = String(text); if (cls) n.className = cls; return n; };
  function stop() { controller?.abort(); controller = null; generation++; }
  function renderModels(models) {
    const list = el('div', null, 'lora-auto-candidates');
    models.forEach(model => {
      const item = el('article', null, 'lora-auto-candidate');
      const heading = el('div', null, 'lora-auto-model-heading');
      heading.append(el('strong', model.name || 'Модель'), el('span', model.available ? 'Совместима' : 'Недоступна'));
      item.append(heading);
      if (model.reason) item.append(el('p', model.reason, 'lora-auto-reason'));
      list.append(item);
    });
    content.replaceChildren(models.length ? list : el('p', 'Список моделей недоступен.', 'muted'));
  }
  async function read() {
    if (!run || document.hidden) return;
    stop(); const current = generation, id = run; controller = new AbortController();
    status.textContent = 'Проверяем совместимость...'; refresh.disabled = true;
    try {
      const response = await fetch(`/api/lora-training/usage/${encodeURIComponent(id)}`, { credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json' }, signal: AbortSignal.any([controller.signal, AbortSignal.timeout(65000)]) });
      if (current !== generation) return;
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(data.error || 'Не удалось проверить совместимость. Попробуйте обновить.');
      }
      const data = await response.json();
      if (current !== generation) return;
      if (data.job_id !== id || typeof data.state !== 'string' || !Array.isArray(data.models) || data.models.some(model => !model || typeof model.available !== 'boolean')) throw new Error('Сервер вернул неполный ответ. Попробуйте обновить.');
      status.textContent = typeof data.message === 'string' && data.message ? data.message : 'Состояние совместимости не указано.';
      renderModels(data.models);
    } catch (error) {
      if (current !== generation) return;
      status.textContent = error.name === 'TimeoutError' ? 'Сервер не ответил. Попробуйте обновить.' : error.message || 'Не удалось проверить совместимость. Попробуйте обновить.';
      content.replaceChildren();
    } finally { if (current === generation) { controller = null; refresh.disabled = false; } }
  }
  refresh.addEventListener('click', read);
  page.addEventListener('lora-training-state', event => {
    const job = event.detail;
    if (job.state !== 'completed') { if (run) { stop(); run = ''; panel.hidden = true; content.replaceChildren(); } return; }
    if (run === job.id) return;
    stop(); run = job.id; panel.hidden = false; content.replaceChildren(); void read();
  });
  page.addEventListener('lora-workspace-reset', () => { stop(); run = ''; panel.hidden = true; content.replaceChildren(); });
  function interrupt() {
    if (controller) { stop(); status.textContent = 'Проверка прервана. Обновите результат.'; refresh.disabled = false; }
  }
  document.addEventListener('visibilitychange', () => { if (document.hidden) interrupt(); });
  window.addEventListener('pagehide', interrupt);
})();

(() => {
  const page = document.querySelector('[data-lora-training-page]');
  const panel = page?.querySelector('[data-checkpoint-versions]');
  if (!panel) return;
  const status = panel.querySelector('[data-checkpoint-status]');
  const list = panel.querySelector('[data-checkpoint-list]');
  const assessments = panel.querySelector('[data-checkpoint-assessments]');
  const refresh = panel.querySelector('[data-checkpoint-refresh]');
  const labels = { verified: 'Файл проверен', missing: 'Файл не найден', changed: 'Файл изменён', unavailable: 'Не удалось подтвердить файл' };
  let run = '', pending, renderedKey = '', nextRead = 0, jobState = '';
  const planner = panel.querySelector('[data-version-plan]');
  const planForm = planner?.querySelector('[data-version-plan-form]');
  const planStatus = planner?.querySelector('[data-version-plan-status]');
  const planOutput = planner?.querySelector('[data-version-plan-output]');
  const planVersions = planner?.querySelector('[data-version-plan-versions]');
  let planRequest, planInventory = '';
  const planEl = (tag, text) => { const el = document.createElement(tag); if (text !== undefined) el.textContent = text; return el; };
  function invalidatePlan() {
    planRequest?.abort();
    planRequest = null;
    planOutput?.replaceChildren();
    if (planStatus) planStatus.textContent = '';
    if (planForm) planForm.querySelector('button').disabled = false;
  }
  function showPlanOptions(data) {
    if (!planner) return;
    const steps = jobState === 'completed'
      ? [...new Set(data.versions.filter(version => version.state === 'verified').map(version => version.step))].sort((a, b) => a - b)
      : [];
    const key = steps.join(',');
    if (key !== planInventory) {
      invalidatePlan();
      const selected = new Set([...planVersions.querySelectorAll('input:checked')].map(input => input.value));
      planVersions.replaceChildren(...steps.map(step => {
        const label = planEl('label');
        label.className = 'ui-choice';
        const choice = planEl('input');
        choice.type = 'checkbox';
        choice.name = 'version_id';
        choice.value = 'step' + step;
        choice.checked = selected.has(choice.value);
        label.append(choice, planEl('span', 'Шаг ' + step));
        return label;
      }));
      planInventory = key;
    }
    planner.hidden = steps.length < 2;
  }
  planForm?.addEventListener('input', invalidatePlan);
  planForm?.addEventListener('submit', async event => {
    event.preventDefault();
    invalidatePlan();
    if (planner.hidden || !run || jobState !== 'completed') return;
    const body = new URLSearchParams(new FormData(planForm));
    const selected = body.getAll('version_id');
    const prompts = planForm.querySelector('[data-version-plan-prompts]').value.split(/\r?\n/).map(x => x.trim()).filter(Boolean);
    const seeds = planForm.querySelector('[data-version-plan-seeds]').value.split(',').map(x => x.trim());
    if (selected.length < 2 || !prompts.length || prompts.length !== seeds.length ||
        (selected.length + 1) * prompts.length > 20 || seeds.some(seed => !/^(?:0|[1-9]\d{0,15})$/.test(seed) || Number(seed) > 2 ** 50)) {
      planStatus.textContent = 'Выберите хотя бы два шага, укажите по одному сиду на сцену и не более 20 кадров в плане.';
      return;
    }
    body.set('csrf', page.dataset.csrf || '');
    body.set('weight', planForm.querySelector('[data-version-plan-weight]').value);
    prompts.forEach((prompt, index) => { body.append('prompt', prompt); body.append('seed', seeds[index]); });
    const request = new AbortController(), id = run;
    planRequest = request;
    planStatus.textContent = 'Проверяем доступность выбранных чекпойнтов…';
    const submit = planForm.querySelector('button');
    submit.disabled = true;
    try {
      const response = await fetch('/api/lora-training/version-comparison-preview/' + encodeURIComponent(id), {
        method: 'POST', credentials: 'same-origin', cache: 'no-store', body,
        headers: { Accept: 'application/json' },
        signal: AbortSignal.any([request.signal, AbortSignal.timeout(35000)]),
      });
      if (!response.ok) throw new Error();
      const data = await response.json();
      if (planRequest !== request || run !== id) return;
      const cases = data.plan?.cases, ids = data.plan?.version_ids, members = data.members;
      if (data.mode !== 'preview_only' || typeof data.plan?.weight !== 'string' || Number(data.plan.weight) !== Number(body.get('weight')) || !Array.isArray(cases) || cases.length !== prompts.length ||
          !Array.isArray(ids) || ids.join(',') !== selected.join(',') || !Array.isArray(members) ||
          data.count !== members.length || data.count !== prompts.length * (selected.length + 1)) throw new Error();
      const groups = cases.map((item, index) => {
        if (item?.prompt !== prompts[index] || item.seed !== seeds[index]) throw new Error();
        const section = planEl('section');
        section.className = 'lora-checkpoint-assessment';
        const variants = members.filter(member => member?.case_index === index);
        if (variants.length !== ids.length + 1 || variants[0].baseline !== true ||
            variants.slice(1).some((member, n) => member.baseline !== false || member.version_id !== ids[n])) throw new Error();
        section.append(planEl('h4', 'Сцена ' + (index + 1) + ' · сид ' + item.seed), planEl('p', item.prompt));
        const variantsList = planEl('ul');
        variantsList.append(planEl('li', 'Без LoRA'), ...ids.map(step => planEl('li', 'Шаг ' + step.slice(4) + ' · вес ' + data.plan.weight)));
        section.append(variantsList);
        return section;
      });
      planOutput.replaceChildren(...groups);
      planStatus.textContent = 'Кадров в плане: ' + data.count + '. Ни одно задание не запущено.';
    } catch {
      if (planRequest === request) planStatus.textContent = 'Не удалось проверить план. Обновите список версий и попробуйте ещё раз.';
    } finally {
      if (planRequest === request) { planRequest = null; submit.disabled = false; }
    }
  });
  function reset() {
    pending?.abort();
    pending = null;
    run = '';
    renderedKey = '';
    nextRead = 0;
    jobState = '';
    panel.hidden = true;
    if (planner) {
      invalidatePlan();
      planner.hidden = true;
      planner.open = false;
      planInventory = '';
      planForm.reset();
      planVersions.replaceChildren();
    }
    list.replaceChildren();
    assessments.replaceChildren();
  }
  function renderComparison(data) {
    const comparison = data.comparison;
    const frames = Array.isArray(data.frames) ? data.frames : [];
    const openCases = new Map([...assessments.querySelectorAll('details')].map(details => [details.dataset.case, details.open]));
    assessments.replaceChildren();
    if (!comparison && !data.frame_total) return;
    const el = (tag, text, className) => {
      const node = document.createElement(tag);
      if (text) node.textContent = text;
      if (className) node.className = className;
      return node;
    };
    const title = el('h3', 'Сравнение чекпойнтов');
    assessments.append(title);
    if (data.frame_total) assessments.append(el('p', `Тестовые кадры: ${frames.length} из ${data.frame_total}`, 'muted'));
    if (comparison && comparison.state !== 'completed') {
      assessments.append(el('p', comparison.state === 'failed' ? 'Сравнение не завершилось. Веса LoRA сохранены.' : 'Не удалось подтвердить результаты сравнения.', 'muted'));
    }
    if (!comparison && jobState === 'completed' && frames.length) assessments.append(el('p', 'Текстовая оценка недоступна.', 'muted'));
    const byCase = new Map();
    for (const frame of frames) {
      if (!Number.isSafeInteger(frame?.case) || !Number.isSafeInteger(frame?.step)) continue;
      byCase.set(`${frame.case}:${frame.step}`, { ...frame, final: frame.step === data.final_step, hasFrame: true });
    }
    for (const item of comparison?.items || []) {
      const key = `${item.case}:${item.step}`;
      byCase.set(key, { ...byCase.get(key), ...item });
    }
    const rows = new Map();
    for (const item of [...byCase.values()].sort((a, b) => a.case - b.case || a.step - b.step)) {
      if (!rows.has(item.case)) rows.set(item.case, []);
      rows.get(item.case).push(item);
    }
    for (const [index, items] of rows) {
      const details = el('details', '', 'lora-checkpoint-case');
      details.dataset.case = String(index);
      details.open = openCases.get(String(index)) ?? index === 1;
      details.append(el('summary', `Тест ${index} · сид ${items[0].seed}`));
      const grid = el('div', '', 'lora-checkpoint-grid');
      for (const item of items) {
        const section = el('section', '', 'lora-checkpoint-assessment');
        const heading = item.final ? `Итоговая LoRA · ${item.step}` : `Шаг ${item.step}`;
        section.append(el('h4', heading));
        if (item.hasFrame) {
          const link = el('a', '', 'lora-checkpoint-frame');
          link.href = `/api/lora-training/checkpoint-versions/${encodeURIComponent(run)}/frames/${item.case}/${item.step}`;
          link.target = '_blank';
          link.rel = 'noopener';
          const image = el('img');
          image.alt = `Тест ${index} · ${heading}`;
          image.loading = 'lazy';
          image.src = link.href;
          link.append(image);
          section.append(link);
        }
        if (item.face_similarity || item.prompt_adherence) {
          const axes = el('dl', '', 'lora-checkpoint-axes');
          for (const [label, value] of [['Сходство лица', item.face_similarity], ['Следование промпту', item.prompt_adherence]]) {
            const axis = el('div');
            axis.append(el('dt', label), el('dd', value));
            axes.append(axis);
          }
          section.append(axes);
        }
        grid.append(section);
      }
      details.append(grid);
      assessments.append(details);
    }
  }
  async function load() {
    if (!run || pending) return;
    const id = run, request = new AbortController();
    pending = request;
    refresh.disabled = true;
    if (!renderedKey) status.textContent = 'Проверяем файлы…';
    try {
      const response = await fetch('/api/lora-training/checkpoint-versions/' + encodeURIComponent(id), {
        credentials: 'same-origin', cache: 'no-store', signal: AbortSignal.any([request.signal, AbortSignal.timeout(35000)]),
      });
      if (!response.ok) throw new Error();
      const data = await response.json();
      if (pending !== request) return;
      if (data.job_id !== id || !Array.isArray(data.versions) || data.versions.some(version => !Number.isSafeInteger(version?.step) || version.step <= 0 || !Object.hasOwn(labels, version.state))) throw new Error();
      const key = JSON.stringify([jobState, data]);
      if (key !== renderedKey) {
        const rows = [...data.versions].sort((a, b) => a.step - b.step).map(version => {
          const row = document.createElement('li');
          const heading = document.createElement('strong');
          heading.textContent = 'Шаг ' + version.step;
          const label = document.createElement('span');
          label.textContent = labels[version.state];
          row.append(heading, label);
          return row;
        });
        list.replaceChildren(...rows);
        renderComparison(data);
        renderedKey = key;
      }
      showPlanOptions(data);
      status.textContent = data.versions.length ? '' : 'В этом запуске промежуточные версии не сохранены.';
    } catch {
      if (pending === request) {
        showPlanOptions({ versions: [] });
        status.textContent = 'Не удалось получить версии. Попробуйте обновить.';
      }
    } finally {
      if (pending === request) { pending = null; refresh.disabled = false; nextRead = Date.now() + 8000; }
    }
  }
  refresh.addEventListener('click', load);
  page.addEventListener('lora-training-state', event => {
    const { id, state, stage } = event.detail;
    if (run !== id) reset();
    const comparing = ['Сравниваем версии LoRA', 'Оцениваем сходство и промпт'].includes(stage);
    if (!run && state !== 'completed' && !comparing) return;
    const changed = state !== jobState;
    jobState = state;
    if (state !== 'completed') showPlanOptions({ versions: [] });
    run = id;
    panel.hidden = false;
    if (changed && pending) { pending.abort(); pending = null; }
    if (changed || comparing && Date.now() >= nextRead) void load();
  });
  page.addEventListener('lora-workspace-reset', reset);
})();
