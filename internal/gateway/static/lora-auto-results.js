(() => {
  'use strict';
  const page = document.querySelector('[data-lora-training-page]');
  const panel = page?.querySelector('[data-auto-results]');
  if (!panel) return;
  const status = panel.querySelector('[data-auto-results-status]');
  const list = panel.querySelector('[data-auto-results-list]');
  const refresh = panel.querySelector('[data-auto-results-refresh]');
  const note = panel.querySelector('[data-auto-selection-note]');
  const labels = { pending: 'Ожидает подготовки', prepared: 'Ожидает запуска', unknown: 'Состояние запуска не подтверждено', submitted: 'Выполняется', available: 'Результат доступен', unavailable: 'Результат недоступен', skipped: 'Пропущено', budget_exhausted: 'Не запущено: исчерпан лимит', failed: 'Ошибка генерации', cancelled: 'Проверка отменена' };
  const assessments = { queued: 'Оценка в очереди', running: 'Идёт оценка', completed: 'Оценка завершена', failed: 'Ошибка оценки', cancelled: 'Оценка отменена', needs_review: 'Оценка ожидает просмотра', blocked: 'Оценка недоступна до проверки содержимого', unavailable: 'Оценка недоступна' };
  const coverageLabels = { generated: 'Генерация доступна', pending: 'Генерация не завершена', skipped: 'Модель пропущена', budget_exhausted: 'Модель не запущена из-за лимита', failed: 'Генерация с ошибкой', cancelled: 'Проверка отменена', unavailable: 'Генерация недоступна' };
  const stateCoverage = { available: 'generated', pending: 'pending', prepared: 'pending', unknown: 'pending', submitted: 'pending', skipped: 'skipped', budget_exhausted: 'budget_exhausted', failed: 'failed', cancelled: 'cancelled', unavailable: 'unavailable' };
  function summary(data) {
    if (data.status === 'preparing') return 'Каталог моделей ещё не подготовлен.';
    if (data.status === 'no_plan') return 'План автопроверки отсутствует.';
    if (data.status === 'empty') return data.models.length === 0 ? 'В каталоге нет моделей для проверки.' : 'Полнота результатов неизвестна. Обновите результаты.';
    const c = data.coverage;
    const keys = ['generated', 'pending', 'skipped', 'budget_exhausted', 'failed', 'cancelled', 'unavailable'];
    if (!c || !Number.isSafeInteger(c.total) || c.total !== data.models.length || keys.some(key => !Number.isSafeInteger(c[key]) || c[key] < 0) || keys.reduce((sum, key) => sum + c[key], 0) !== c.total) return 'Полнота результатов неизвестна. Обновите результаты.';
    const actual = Object.fromEntries(keys.map(key => [key, 0]));
    for (const model of data.models) { if (!Object.hasOwn(actual, model.coverage) || model.coverage !== (stateCoverage[model.state] || 'unavailable')) return 'Полнота результатов неизвестна. Обновите результаты.'; actual[model.coverage]++; }
    if (keys.some(key => actual[key] !== c[key])) return 'Полнота результатов неизвестна. Обновите результаты.';
    const expected = c.total === 0 ? 'empty' : c.pending ? 'in_progress' : c.generated === c.total ? 'all_generated' : c.generated ? 'partial' : 'no_results';
    if (data.status !== expected) return 'Полнота результатов неизвестна. Обновите результаты.';
    const prefixes = { in_progress: 'Проверка не завершена.', all_generated: 'Результаты генерации доступны для всех моделей.', partial: 'Доступна только часть результатов генерации.', no_results: 'Доступных результатов генерации нет.' };
    if (!prefixes[data.status]) return 'Полнота результатов неизвестна. Обновите результаты.';
    const parts = [`Доступно: ${c.generated} из ${c.total}`];
    for (const [key, label] of [['pending', 'ожидают'], ['skipped', 'пропущены'], ['budget_exhausted', 'не запущены из-за лимита'], ['failed', 'с ошибкой'], ['cancelled', 'отменены'], ['unavailable', 'недоступны']]) if (c[key]) parts.push(`${label}: ${c[key]}`);
    return `${prefixes[data.status]} ${parts.join('; ')}. Оценки показаны отдельно.`;
  }
  let run = '', epoch = 0, controller;
  const stop = () => { epoch++; controller?.abort(); controller = null; refresh.disabled = false; };
  const node = (tag, text) => { const el = document.createElement(tag); el.textContent = text; return el; };
  async function select(model, button, feedback) {
    const id = run;
    button.disabled = true; feedback.textContent = 'Сохраняем...';
    try {
      const body = new URLSearchParams({ csrf: page.dataset.csrf || '', model: model.model, result_revision: String(model.result_revision), result_sha256: model.result_sha256 });
      const response = await fetch(`/api/lora-training/auto-select/${encodeURIComponent(id)}`, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/x-www-form-urlencoded;charset=UTF-8' }, body, signal: AbortSignal.timeout(65000) });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Не удалось сохранить выбор.');
      if (!data.saved || data.visibility !== 'private') throw new Error('Ответ сервера неполон. Обновите результаты.');
      if (run === id) {
        feedback.textContent = data.created ? 'Превью и черновик сохранены приватно.' : 'Превью уже было сохранено; существующее описание не изменено.';
        const row = button.closest('article');
        if (row && !row.querySelector('[data-private-preview-link]')) { const link = node('a', 'Открыть сохранённое превью'); link.href = `/api/lora-training/private-review/${encodeURIComponent(id)}/preview`; link.dataset.privatePreviewLink = ''; row.append(link); }
      }
    } catch (error) { if (run === id) feedback.textContent = error.name === 'TimeoutError' ? 'Ответ потерян. Повторите выбор или обновите результаты.' : error.message || 'Не удалось сохранить выбор.'; }
    finally { if (run === id && button.isConnected) button.disabled = false; }
  }
  async function retry(model, button, feedback) {
    const id = run;
    button.disabled = true;
    try {
      const body = new URLSearchParams({ csrf: page.dataset.csrf || '', model: model.model });
      const response = await fetch(`/api/lora-training/auto-retry/${encodeURIComponent(id)}`, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/x-www-form-urlencoded;charset=UTF-8' }, body, signal: AbortSignal.timeout(15000) });
      const data = await response.json().catch(() => ({}));
      if (!response.ok || data.accepted !== true) throw new Error(data.error || 'Не удалось повторить проверку.');
      if (run === id) { feedback.textContent = 'Повтор запрошен.'; await read(); }
    } catch (error) { if (run === id) feedback.textContent = error.name === 'TimeoutError' ? 'Ответ потерян. Обновите результаты.' : error.message || 'Не удалось повторить проверку.'; }
    finally { if (run === id && button.isConnected) button.disabled = false; }
  }
  async function read() {
    if (!run || document.hidden) return;
    stop(); const current = epoch, id = run; controller = new AbortController(); refresh.disabled = true; status.textContent = 'Загрузка...';
    try {
      const response = await fetch(`/api/lora-training/auto-results/${encodeURIComponent(id)}`, { credentials: 'same-origin', cache: 'no-store', signal: AbortSignal.any([controller.signal, AbortSignal.timeout(15000)]) });
      if (!response.ok) throw new Error('Не удалось загрузить результаты. Попробуйте обновить.');
      const data = await response.json();
      if (current !== epoch) return;
      if (data.job_id !== id || !Array.isArray(data.models)) throw new Error('Ответ сервера неполон. Попробуйте обновить.');
      const fragment = document.createDocumentFragment();
      if (note) note.textContent = data.selection_enabled ? 'Генерации хранятся ограниченное время. Выбранное превью и описание сохраняются только для вас; заменить превью пока нельзя.' : 'Генерации хранятся ограниченное время. Сохранение пока недоступно.';
      data.models.forEach(model => {
        if (typeof model.model !== 'string' || typeof model.state !== 'string') return;
        const row = document.createElement('article'); row.className = 'lora-auto-results-row';
        const preparationFailed = model.state === 'failed' && model.failure_stage === 'input_preparation';
        row.append(node('strong', model.name || model.model), node('span', preparationFailed ? 'Ошибка подготовки' : labels[model.state] || 'Состояние неизвестно'));
        if (coverageLabels[model.coverage]) { const coverage = node('p', `Покрытие: ${preparationFailed ? 'Модель не запущена' : coverageLabels[model.coverage]}`); coverage.className = 'lora-auto-results-detail'; row.append(coverage); }
        if (model.reason) { const reason = node('p', model.reason === 'reference_unavailable' ? 'Нет проверенного референса.' : model.reason === 'budget_exhausted' ? 'Недостаточно оставшегося лимита.' : model.reason); reason.className = 'lora-auto-results-detail'; row.append(reason); }
        if (model.state === 'failed' && model.can_retry === true) { const action = node('button', 'Повторить проверку'); action.type = 'button'; const feedback = node('p', ''); feedback.className = 'lora-auto-results-detail'; feedback.setAttribute('role', 'status'); action.addEventListener('click', () => { void retry(model, action, feedback); }); row.append(action, feedback); }
        if (model.assessment_state && assessments[model.assessment_state]) { const assessment = node('p', assessments[model.assessment_state]); assessment.className = 'lora-auto-results-detail'; row.append(assessment); }
        if (model.state === 'available' && !model.assessment_state) { const assessment = node('p', 'Сохранённая оценка отсутствует.'); assessment.className = 'lora-auto-results-detail'; row.append(assessment); }
        if (data.selection_enabled && model.can_select === true && model.assessment_state === 'needs_review' && typeof model.assessment_description === 'string' && model.assessment_description) { const description = node('p', model.assessment_description); description.className = 'lora-auto-results-detail'; row.append(description); }
        if (model.face_similarity && model.prompt_adherence) {
          const axes = document.createElement('dl');
          axes.className = 'lora-auto-results-axes lora-auto-results-detail';
          axes.append(node('dt', 'Сходство лица'), node('dd', model.face_similarity),
            node('dt', 'Следование промпту'), node('dd', model.prompt_adherence));
          row.append(axes);
        }
        if (model.state === 'available' && typeof model.comparison === 'string') {
          try { const url = new URL(model.comparison, location.origin); if (url.origin === location.origin && url.pathname === '/generate' && url.searchParams.has('lora_comparison')) { const link = node('a', 'Открыть сравнение'); link.href = url.href; row.append(link); } } catch (_) {}
        }
        if (data.selection_enabled && model.private_preview === true) { const link = node('a', 'Открыть сохранённое превью'); link.href = `/api/lora-training/private-review/${encodeURIComponent(run)}/preview`; link.dataset.privatePreviewLink = ''; row.append(link); }
        if (model.private_preview_blocked === true) { const message = node('p', 'Сохранённое превью скрыто до проверки содержимого.'); message.className = 'lora-auto-results-detail'; row.append(message); }
        if (data.selection_enabled && model.can_select === true && Number.isSafeInteger(model.result_revision) && /^[a-f0-9]{64}$/.test(model.result_sha256 || '')) {
          const action = node('button', 'Выбрать превью и описание'); action.type = 'button';
          const feedback = node('p', ''); feedback.className = 'lora-auto-results-detail'; feedback.setAttribute('role', 'status');
          action.addEventListener('click', () => { void select(model, action, feedback); }); row.append(action, feedback);
        }
        fragment.append(row);
      });
      list.replaceChildren(fragment);
      status.textContent = summary(data);
    } catch (error) { if (current === epoch) { list.replaceChildren(); if (note) note.textContent = 'Генерации хранятся ограниченное время. Сохранение пока недоступно.'; status.textContent = error.name === 'TimeoutError' ? 'Сервер не ответил. Попробуйте обновить.' : error.message || 'Не удалось загрузить результаты.'; } }
    finally { if (current === epoch) { controller = null; refresh.disabled = false; } }
  }
  refresh.addEventListener('click', read);
  page.addEventListener('lora-training-state', event => { const job = event.detail; if (job.state !== 'completed') { stop(); run = ''; panel.hidden = true; list.replaceChildren(); return; } if (run === job.id) return; stop(); run = job.id; panel.hidden = false; list.replaceChildren(); void read(); });
  page.addEventListener('lora-workspace-reset', () => { stop(); run = ''; panel.hidden = true; list.replaceChildren(); });
  document.addEventListener('visibilitychange', () => { if (document.hidden && controller) { stop(); status.textContent = 'Загрузка прервана. Обновите результаты.'; } });
  window.addEventListener('pagehide', stop);
})();
