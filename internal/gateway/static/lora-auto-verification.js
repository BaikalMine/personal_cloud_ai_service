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
  function reset() {
    pending?.abort();
    pending = null;
    run = '';
    renderedKey = '';
    nextRead = 0;
    jobState = '';
    panel.hidden = true;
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
      status.textContent = data.versions.length ? '' : 'В этом запуске промежуточные версии не сохранены.';
    } catch {
      if (pending === request) status.textContent = 'Не удалось получить версии. Попробуйте обновить.';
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
    run = id;
    panel.hidden = false;
    if (changed && pending) { pending.abort(); pending = null; }
    if (changed || comparing && Date.now() >= nextRead) void load();
  });
  page.addEventListener('lora-workspace-reset', reset);
})();
