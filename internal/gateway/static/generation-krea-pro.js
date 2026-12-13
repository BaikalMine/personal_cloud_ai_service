(function (root) {
  const bind = ({ form, onChange = () => {} }) => {
    const target = form.querySelector('[data-krea-pro-controls]');
    const hidden = form.elements.krea_pro_settings;
    if (!target || !hidden) return { sync() {} };
    let options = [], previous = null, ready = false;
    const upscaler = form.elements.krea_pro_upscaler;
    const relayScale = form.elements.krea_pro_relay_scale;
    const notice = form.querySelector('[data-krea-upscale-notice]');
    const read = () => { try { return JSON.parse(hidden.value || '{}'); } catch (_) { return {}; } };
    const controls = new Map();
    const toolbar = form.querySelector('.effect-toolbar');
    const groups = toolbar.querySelector('[data-effect-group]');
    const active = toolbar.querySelector('[data-effects-active]');
    const counter = form.querySelector('[data-effects-count]');
    const quick = document.createElement('div');
    quick.className = 'studio-quick-effects';
    quick.setAttribute('role', 'group');
    quick.setAttribute('aria-label', 'Детализация');
    quick.hidden = true;
    form.querySelector('.studio-models')?.append(quick);
    const empty = document.createElement('p');
    empty.className = 'muted';
    empty.textContent = 'Нет включённых эффектов';
    let editing = null, lastGroup = '';
    const activeOnly = () => active.getAttribute('aria-pressed') === 'true';
    const refresh = () => {
      let total = 0, shown = 0;
      for (const [id, entry] of controls) {
        const enabled = !!entry.toggle?.checked;
        if (enabled) total++;
        const visible = (id !== '4150' || upscaler.value === 'relay') &&
          (activeOnly() ? enabled : entry.group === groups.value);
        if (visible) shown++;
        entry.section.hidden = !visible;
        entry.section.classList.toggle('effect-enabled', enabled);
        const open = visible && editing === id;
        entry.edit.setAttribute('aria-expanded', String(open));
        entry.grid.hidden = !open;
      }
      empty.hidden = shown > 0;
      active.querySelector('b').textContent = String(total);
      if (counter) {
        counter.hidden = hidden.disabled || !total;
        counter.textContent = String(total);
      }
    };
    const selectGroup = (group, id = null) => {
      editing = id;
      active.setAttribute('aria-pressed', 'false');
      groups.value = lastGroup = group;
      refresh();
    };
    groups.addEventListener('change', () => selectGroup(groups.value));
    active.addEventListener('click', () => {
      editing = null;
      active.setAttribute('aria-pressed', String(!activeOnly()));
      groups.value = activeOnly() ? '' : lastGroup;
      refresh();
    });
    const isDetailer = id => id === '4163' || id === '4165';
    const maskSources = {
      'YOLO native mask': {
        yolo: true,
        label: 'YOLO · собственная маска',
        hint: 'Объект задают модель и классы YOLO. Чтобы описать объект словами, выберите «SAM 3.1 по тексту».',
      },
      'SAM 3.1 text': {
        sam: true,
        label: 'SAM 3.1 по тексту',
        hint: 'SAM ищет объект по описанию, без YOLO. Укажите, что выделить.',
      },
      'YOLO + SAM 3.1': {
        yolo: true, sam: true,
        label: 'YOLO + SAM 3.1 · пересечение',
        hint: 'По тексту SAM уточняет маску YOLO. Останется только общая область, например ручка найденной чашки.',
      },
      'External mask': {
        label: 'Внешняя маска · Фото 2',
        hint: 'В режиме «Изменить область» добавьте готовую маску в Фото 2. Для выбора словами используйте «SAM 3.1 по тексту».',
      },
    };
    const detailerName = option => option.label.split(' · ')[0];
    const validateTarget = input => {
      input.setCustomValidity(input.required && !/[^\s,]/.test(input.value) ? 'Укажите, что выделить на изображении.' : '');
    };
    const setupDetailer = entry => {
      const field = name => entry.fields.get(name);
      const row = name => field(name).closest('label');
      const caption = name => row(name).querySelector('.ui-field-label');
      const hint = (name, parent) => {
        const note = document.createElement('small');
        note.id = entry.grid.id + '-' + name + '-hint';
        field(name).setAttribute('aria-label', caption(name).textContent);
        field(name).setAttribute('aria-describedby', note.id);
        parent.append(note);
        return note;
      };
      for (const name of ['source', 'yolo', 'preview_only']) row(name).classList.add('detailer-wide');
      row('source').after(row('target'));
      row('detail_prompt').before(row('confidence'), row('sam_threshold'), row('preview_only'));
      row('preview_only').prepend(field('preview_only'));
      entry.sourceHint = hint('source', row('source'));
      entry.targetLabel = caption('target');
      field('target').rows = field('labels').rows = 1;
      caption('labels').textContent = 'Классы модели YOLO через запятую · all = все';
      field('labels').placeholder = 'Например: cup';
      hint('preview_only', caption('preview_only')).textContent =
        'Без перерисовки. Только на последнем включённом проходе без апскейла.';
      caption('detail_prompt').textContent = 'Промт перерисовки · что изменить внутри маски';
      field('detail_prompt').placeholder = 'Например: белая керамика с синим узором';
    };
    const write = (id, name, value, commit = true) => {
      const state = read();
      if (name === 'enabled') { state.enabled ||= {}; state.enabled[id] = value; }
      else { state.nodes ||= {}; state.nodes[id] ||= {}; state.nodes[id][name] = value; }
      hidden.value = JSON.stringify(state);
      hidden.dispatchEvent(new Event('input', { bubbles: true }));
      if (commit) onChange();
    };
    const sync = () => {
      const state = read();
      const kind = upscaler.value;
      upscaler.disabled = hidden.disabled;
      notice.hidden = kind !== 'choose';
      upscaler.setCustomValidity(kind === 'choose' ? notice.textContent : '');
      if (relayScale) {
        relayScale.disabled = hidden.disabled || kind !== 'relay';
        relayScale.closest('label').hidden = kind !== 'relay';
      }
      const current = JSON.stringify([hidden.value, hidden.disabled, kind]);
      if (!ready || current === previous) return;
      previous = current;
      quick.hidden = hidden.disabled || !quick.childElementCount;
      for (const option of options) {
        const entry = controls.get(option.id);
        const enabled = option.id === '4150' ? kind === 'relay' : state.enabled?.[option.id] ?? option.enabled;
        if (entry.toggle) {
          entry.toggle.checked = enabled;
          entry.toggle.disabled = hidden.disabled;
          if (entry.quick) entry.quick.checked = enabled;
          if (!enabled && activeOnly() && editing === option.id) editing = null;
        }
        const detailer = isDetailer(option.id);
        const source = state.nodes?.[option.id]?.source ?? option.fields.find(f => f.name === 'source')?.default ?? '';
        const mode = maskSources[source];
        const maskOnly = state.nodes?.[option.id]?.preview_only;
        if (detailer) {
          const name = detailerName(option);
          entry.edit.textContent = name + ' · ' + (mode?.label ?? source);
          entry.sourceHint.textContent = (enabled ? '' : 'Включите ' + name + ' для настройки. ') + (mode?.hint ?? '');
          const object = entry.fields.get('target');
          object.required = source === 'SAM 3.1 text';
          object.placeholder = mode?.yolo ? 'Например: ручка чашки' : 'Например: чашка';
          entry.targetLabel.textContent = object.required ? 'Что выделить · SAM 3.1 (обязательно)' : 'Что выделить внутри маски YOLO · SAM 3.1';
        }
        for (const field of option.fields) {
          const input = entry.fields.get(field.name);
          if (!input) continue;
          const value = state.nodes?.[option.id]?.[field.name] ?? field.default;
          if (input.type === 'checkbox') input.checked = Boolean(value);
          else if (document.activeElement !== input || (detailer && ['COMBO', 'STRING'].includes(field.type))) input.value = String(value ?? '');
          const inactive = detailer && (
            (!mode?.yolo && ['yolo','labels','confidence'].includes(field.name)) ||
            (!mode?.sam && ['target','sam_threshold'].includes(field.name)) ||
            (maskOnly && ['detail_prompt','denoise','feather','inpaint_resolution','steps','cfg'].includes(field.name))
          );
          if (detailer) input.closest('label').hidden = Boolean(inactive);
          input.disabled = hidden.disabled || (option.toggle && !enabled) || Boolean(inactive);
          if (detailer && field.name === 'target') validateTarget(input);
        }
      }
      refresh();
    };
    const build = () => {
      target.replaceChildren();
      const categories = new Set(options.map(option => option.section));
      const all = new Option('Все группы', '');
      all.hidden = true;
      groups.add(all);
      for (const category of categories) groups.add(new Option(category, category));
      groups.value = lastGroup = categories.has('Детализация') ? 'Детализация' : options[0].section;
      toolbar.hidden = false;
      target.append(empty);
      for (const option of options) {
        const detailer = isDetailer(option.id);
        const section = document.createElement('section'); section.className = 'effect';
        const title = document.createElement('div'); title.className = 'effect-row';
        const edit = document.createElement('button');
        edit.type = 'button'; edit.className = 'effect-edit'; edit.textContent = option.label;
        edit.setAttribute('aria-controls', 'effect-fields-' + option.id);
        const entry = { fields: new Map(), toggle: null, grid: null, section, edit, group: option.section };
        if (option.toggle && option.id !== '4150') {
          const label = document.createElement('label'); label.className = 'effect-switch';
          const toggle = document.createElement('input'); toggle.type = 'checkbox';
          toggle.setAttribute('aria-label', detailer ? detailerName(option) : option.label); toggle.dataset.kreaProToggle = option.id;
          label.append(toggle); title.append(label);
          entry.toggle = toggle;
          toggle.addEventListener('change', () => {
            write(option.id, 'enabled', toggle.checked); previous = null; sync();
            if (section.hidden) active.focus({ preventScroll: true });
          });
        }
        title.append(edit);
        edit.addEventListener('click', () => {
          editing = editing === option.id ? null : option.id;
          refresh();
          title.scrollIntoView({ block: 'nearest' });
        });
        section.addEventListener('studio-reveal', () => selectGroup(option.section, option.id));
        section.append(title);
        const grid = document.createElement('div'); grid.className = 'ui-field-grid krea-pro-field-grid'; entry.grid = grid;
        grid.id = 'effect-fields-' + option.id;
        for (const field of option.fields) {
          if (option.id === '4150' && ['source', 'upscale'].includes(field.name)) continue;
          const label = document.createElement('label'); label.className = field.type === 'BOOLEAN' ? 'ui-choice' : 'ui-field';
          const text = document.createElement('span'); text.className = 'ui-field-label'; text.textContent = field.label;
          let input;
          if (field.type === 'COMBO') {
            input = document.createElement('select');
            for (const value of field.choices) {
              const item = document.createElement('option'); item.value = value;
              item.textContent = detailer && field.name === 'source' ? maskSources[value]?.label ?? value :
                field.name === 'yolo' ? value.replace('segm/ProGradeLocal\\', '') : value;
              input.append(item);
            }
          } else {
            input = document.createElement(field.type === 'STRING' ? 'textarea' : 'input');
            if (field.type === 'STRING') { input.rows = 3; input.maxLength = 8000; }
            else if (field.type === 'BOOLEAN') input.type = 'checkbox';
            else { input.type = 'number';
              // ComfyUI's widget step is an editor increment, not a value constraint.
              input.step = field.type === 'INT' ? '1' : 'any';
              input.inputMode = field.type === 'INT' ? 'numeric' : 'decimal'; input.required = true;
              if (field.min !== undefined) input.min = String(field.min); if (field.max !== undefined) input.max = String(field.max); }
          }
          input.dataset.kreaProNode = option.id; input.dataset.kreaProField = field.name;
          label.append(text, input); grid.append(label); entry.fields.set(field.name, input);
          if (detailer && field.type === 'STRING') {
            // Save text before blur, but defer the full workflow refresh until change.
            input.addEventListener('input', () => {
              if (field.name === 'target') validateTarget(input);
              write(option.id, field.name, input.value, false);
            });
            input.addEventListener('change', () => onChange());
            continue;
          }
          input.addEventListener('change', () => {
            if (!input.checkValidity()) { input.reportValidity(); return; }
            const value = field.type === 'BOOLEAN' ? input.checked : ['INT','FLOAT'].includes(field.type) ? Number(input.value) : input.value;
            write(option.id, field.name, value);
            if (detailer) sync();
          });
        }
        if (detailer) setupDetailer(entry);
        section.append(grid); target.append(section); controls.set(option.id, entry);
      }
      for (const id of ['4013', '4014', '4015']) {
        const entry = controls.get(id);
        if (!entry?.toggle) continue;
        const label = document.createElement('label');
        const box = document.createElement('input');
        box.type = 'checkbox';
        box.addEventListener('change', () => {
          if (box.checked !== entry.toggle.checked) entry.toggle.click();
        });
        entry.quick = box;
        label.append(box, entry.toggle.getAttribute('aria-label'));
        quick.append(label);
      }
      ready = true; previous = null; sync();
      document.addEventListener('workspace-find-settings', ({ detail: add }) => {
        if (hidden.disabled || target.closest('[inert], [hidden]:not([data-studio-settings-panel])')) return;
        for (const option of options) {
          if (option.id === '4150' && upscaler.value !== 'relay') continue;
          const entry = controls.get(option.id);
          add(option.section, entry.edit.textContent, () => {
            form.querySelector('[data-dock-settings]').click();
            selectGroup(option.section, option.id);
            entry.edit.scrollIntoView({ block: 'center' });
            entry.edit.focus({ preventScroll: true });
          }, [
            option.section === 'Детализация' ? 'детейлер детаилер детайлер detailer' : '',
            isDetailer(option.id) ? 'что выделить объект по тексту YOLO SAM 3.1 пересечение промт перерисовки' : '',
            option.fields.some(field => field.name === 'sharpen') ? 'резкость чёткость' : '',
            ...option.fields.map(field => field.label),
          ].join(' '));
        }
      });
    };
    const selectUpscaler = () => {
      const state = read();
      if (state.enabled) { delete state.enabled['4046']; delete state.enabled['4150']; }
      if (state.nodes) delete state.nodes['4046'];
      if (relayScale && !relayScale.value) relayScale.selectedIndex = 0;
      hidden.value = JSON.stringify(state);
      previous = null; sync();
      hidden.dispatchEvent(new Event('input', { bubbles: true }));
      onChange();
    };
    upscaler?.addEventListener('change', selectUpscaler);
    relayScale?.addEventListener('change', () => { previous = null; sync(); onChange(); });
    sync();
    fetch('/static/krea-pro-options.json', { credentials: 'same-origin', cache: 'no-store' }).then(response => {
      if (!response.ok) throw new Error('catalog'); return response.json();
    }).then(data => { options = data.filter(option => option.id !== '4046' && (option.id !== '4150' || relayScale)); build(); }).catch(() => {
      const message = document.createElement('p'); message.className = 'error'; message.textContent = 'Не удалось загрузить дополнительные настройки Ultra.'; target.replaceChildren(message);
    });
    return {
      sync() { previous = null; sync(); },
      restore(values) {
        const relay = values.krea_pro_upscaler === 'relay';
        const scale = String(values.krea_pro_relay_scale || 2);
        const unsupported = relay && !Array.from(relayScale?.options || []).some(option => option.value === scale);
        const choose = unsupported || root.AIGatewayGeneration.output.kreaUpscalerNeedsChoice(values);
        return { ...values, krea_pro_upscaler: choose ? 'choose' : relay ? 'relay' : 'none', krea_pro_settings: values.krea_pro_settings || '{}' };
      },
    };
  };
  root.AIGatewayGeneration ||= {}; root.AIGatewayGeneration.kreaPro = { bind };
})(window);
