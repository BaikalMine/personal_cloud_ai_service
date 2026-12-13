(() => {
  const page = document.querySelector("[data-lora-training-page]");
  if (!page || !window.AIGatewayLoraDataset || !window.AIGatewayLoraCaptions) return;
  const captions = window.AIGatewayLoraCaptions;
  const find = (selector) => page.querySelector(selector);
  const form = find("[data-lora-training-form]");
  const autoPlanEnabled = find('[data-auto-plan-enabled]');
  const autoPlanLimit = find('[data-auto-plan-limit]');
  const autoCase = find('[data-auto-case]');
  const autoPrompt = find('[data-auto-case-prompt]');
  const autoSeed = find('[data-auto-case-seed]');
  const syncAutoCase = () => {
    autoCase.hidden = autoPlanLimit.disabled = autoPrompt.disabled = autoSeed.disabled = !autoPlanEnabled.checked;
  };
  autoPlanEnabled.addEventListener('change', syncAutoCase);
  const grid = find("[data-lora-dataset-grid]");
  const fileInput = find("[data-lora-images]");
  const select = find("[data-dataset-select]");
  const dialog = find("[data-dataset-dialog]");
  const dialogContent = find("[data-dataset-dialog-content]");
  const csrf = page.dataset.csrf;
  const epochMode = find("[data-training-by-epochs]");
  const epochInput = find("[data-training-epochs]");
  const stepInput = find("[data-training-step-count]");
  const saveCheckpoints = find("[data-training-save-checkpoints]");
  const comparison = find("[data-checkpoint-cases]");
  const comparisonDraft = comparison.querySelector("[data-checkpoint-draft]");
  const comparisonPrompt = comparison.querySelector("[data-checkpoint-prompt]");
  const comparisonAssistant = comparison.querySelector("[data-checkpoint-assistant]");
  const comparisonStatus = comparison.querySelector("[data-checkpoint-assistant-status]");
  const pickReference = find("[data-checkpoint-pick-reference]");
  const referenceControls = comparison.querySelector("[data-checkpoint-reference-controls]");
  const referenceSelect = comparison.querySelector("[data-checkpoint-reference-select]");
  const markReference = comparison.querySelector("[data-checkpoint-mark-reference]");
  const comparisonSeeds = [...comparison.querySelectorAll("[data-checkpoint-seed]")];
  const sceneMatrix = () => comparisonPrompt.value.split(/\r?\n/).map(line => line.trim()).filter(Boolean)
    .flatMap(prompt => comparisonSeeds.filter(input => input.value !== "").map(input => ({prompt, seed: input.value})));
  // Keep exact legacy pairs (including order and sparse plans) until the user edits the comparison.
  let restoredCases = null;
  const comparisonCases = () => restoredCases || sceneMatrix();
  const comparisonValid = cases => cases.length <= 4 && cases.every(item => new TextEncoder().encode(item.prompt).length <= 4096 && /^(0|[1-9][0-9]{0,9})$/.test(item.seed) && Number(item.seed) <= 4294967295) && new Set(cases.map(item => JSON.stringify([item.prompt,item.seed]))).size === cases.length;
  const useSceneMatrix = () => { restoredCases = null; find('[data-checkpoint-legacy]').hidden = true; };
  const defaultEpochs = Number(epochInput.defaultValue);
  const minSteps = 100, maxSteps = 5000;
  const epochCount = () => {
    const count = epochInput.valueAsNumber;
    return Number.isInteger(count) && count >= 1 && count <= Number(epochInput.max) ? count : 0;
  };
  const syncDuration = () => {
    find("[data-training-epochs-field]").hidden = !epochMode.checked;
    epochInput.disabled = !epochMode.checked;
    find("[data-training-steps-field]").hidden = stepInput.disabled = epochMode.checked;
  };
  const fields = ["name", "output_name", "trigger_word", "concept_type", "profile_id", "preset", "resolution", "global_caption"];
  const settings = () => Object.fromEntries(fields.map((name) => {
    const value = new FormData(form).get(name) || "";
    return [name, name === "resolution" ? Number(value) : value];
  }));
  const defaults = { version: 1, settings: settings(), images: [] };
  const files = new Map();
  const urls = new Map();
  const captionStates = new Map();
  const cards = new Map();
  let operation = "";
  let uploading = false;
  let captionAction = false;
  let captionPoller;
  let captionPanel;
  let inlineCaption;
  let qualityInspector;
  let qualityRefresh;
  const refreshCaptionQuality = () => {
    if (!qualityInspector?.state.hasRun) return;
    clearTimeout(qualityRefresh);
    qualityRefresh = setTimeout(renderItems, 200);
  };
  let previousTrigger = defaults.settings.trigger_word;
  let triggerEdited = Boolean(previousTrigger);
  let outputEdited = false;
  let pendingDatasetID = "";
  let pendingFrame = null;
  let dialogEpoch = 0;
  const initialTarget = window.AIGatewayLoraDataset.editorTarget(window.location.search);
  const initialQuery = new URLSearchParams(window.location.search);
  const startEmpty = !initialTarget && (initialQuery.get("new") === "1" || initialQuery.has('run'));
  const setEditorAddress = (target = {}) => {
    const address = new URL(window.location.href);
    for (const key of ["dataset", "image", "asset", "version", "new"]) address.searchParams.delete(key);
    for (const [key, value] of Object.entries(target)) address.searchParams.set(key, value);
    if (!target.dataset && !target.version) address.searchParams.set("new", "1");
    history.replaceState(history.state, "", address);
  };
  const id = window.AIGatewayLoraDataset.createID;
  const formatBytes = (bytes) => `${((Number(bytes) || 0) / 1048576).toFixed(1)} МБ`;
  const plural = (count) => `${count} ${count % 10 === 1 && count % 100 !== 11 ? "изображение" : count % 10 >= 2 && count % 10 <= 4 && !(count % 100 >= 12 && count % 100 <= 14) ? "изображения" : "изображений"}`;
  const node = (tag, text, className = "") => { const result = document.createElement(tag); result.textContent = text; result.className = className; return result; };
  const icons = () => {
    if (!window.lucide) return;
    const pending = page.querySelectorAll("i[data-lucide]");
    if (!pending.length) return;
    // Replacing an existing SVG during field blur can discard a pending click.
    for (const mark of pending) mark.dataset.loraIcon = mark.dataset.lucide;
    window.lucide.createIcons({ nameAttr: "data-lora-icon", attrs: { "aria-hidden": "true", width: 18, height: 18 } });
    for (const mark of page.querySelectorAll("svg[data-lora-icon]")) mark.removeAttribute("data-lora-icon");
  };
  const iconButton = (icon, label, action, extra = "") => {
    const button = node("button", "", `ghost dataset-icon ${extra}`);
    button.type = "button"; button.title = label; button.setAttribute("aria-label", label);
    const mark = document.createElement("i"); mark.dataset.lucide = icon; button.append(mark);
    button.addEventListener("click", action); return button;
  };
  const feedback = (message, error = false) => {
    const target = find("[data-dataset-feedback]"); target.hidden = !message; target.textContent = message;
    target.classList.toggle("is-error", error); target.classList.toggle("is-success", !error);
    const modalStatus = dialogContent.querySelector("[data-dialog-status]");
    if (modalStatus) { modalStatus.textContent = message; modalStatus.classList.toggle("is-error", error); }
    captionPanel?.refresh();
    inlineCaption?.refresh();
  };
  const request = async (suffix, method = "GET", data, options = {}) => {
    const multipart = data instanceof FormData;
    const response = await fetch(`/api/lora-datasets${suffix}`, {
      method, credentials: "same-origin", cache: "no-store",
      headers: { Accept: "application/json", ...(method === "POST" ? { "X-CSRF-Token": csrf } : {}),
        ...(!multipart && data !== undefined ? { "Content-Type": "application/json" } : {}), ...options.headers },
      body: data === undefined ? undefined : multipart ? data : JSON.stringify(data),
      signal: options.signal ? AbortSignal.any([options.signal, AbortSignal.timeout(15000)]) : AbortSignal.timeout(multipart ? 900000 : 60000),
    });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) { const error = new Error(payload.error || `Сервис ответил HTTP ${response.status}.`); error.status = response.status; throw error; }
    return payload;
  };
  const controller = window.AIGatewayLoraDataset.createController({ request, defaults, onChange: (state, kind) => {
    if (kind === "load") {
      autoPlanEnabled.checked = false;
      autoPrompt.value = "";
      autoSeed.value = autoSeed.defaultValue;
      syncAutoCase();
      (state.manifest.settings.epochs ? epochMode : form.elements.training_duration[0]).checked = true;
      epochInput.value = state.manifest.settings.epochs || defaultEpochs;
      stepInput.value = state.manifest.settings.steps || "";
      const cases = state.manifest.settings.checkpoint_cases || [];
      comparisonPrompt.value = [...new Set(cases.map(item => item.prompt))].join("\n");
      comparisonDraft.value = "";
      comparisonStatus.textContent = "";
      const seeds = [...new Set(cases.map(item => item.seed))];
      comparisonSeeds.forEach((input, i) => { input.value = cases.length ? seeds[i] ?? "" : input.defaultValue; });
      restoredCases = cases.length ? cases : null;
      const legacy = find('[data-checkpoint-legacy]');
      legacy.hidden = !cases.length || sceneMatrix().length === cases.length;
      legacy.textContent = legacy.hidden ? '' : 'Сохранены отдельные пары: ' + cases.map(item => item.prompt + ' · ' + item.seed).join('; ') + '. При редактировании сиды станут общими.';
      comparison.open = cases.length > 0;
      syncDuration();
      qualityInspector?.reset(state.assets);
      captionPanel?.close();
      inlineCaption?.close();
      for (const name of fields) for (const input of form.querySelectorAll(`[name="${name}"]`)) {
        if (input.type === "radio") input.checked = input.value === String(state.manifest.settings[name]);
        else input.value = state.manifest.settings[name] ?? "";
      }
      previousTrigger = state.manifest.settings.trigger_word;
      triggerEdited = Boolean(previousTrigger);
      outputEdited = Boolean(state.manifest.settings.output_name);
      captionStates.clear(); captionPoller?.select(state.dataset?.id, true); renderItems();
    }
    if (kind === "items") renderItems();
    if (kind === "list" || kind === "load") {
      captionPoller?.select(state.dataset?.id);
      select.replaceChildren(...[...(!state.dataset ? [{ id: "", name: "Новый набор" }] : []), ...state.datasets].map((item) => new Option(item.name || "Без названия", item.id)));
      if (state.dataset && ![...select.options].some((item) => item.value === state.dataset.id)) select.add(new Option(state.dataset.name || "Без названия", state.dataset.id));
      select.value = state.dataset?.id || "";
      if (state.ready) {
        const target = window.AIGatewayLoraDataset.editorTarget(window.location.search);
        if (state.dataset && target?.dataset !== state.dataset.id) setEditorAddress({ dataset: state.dataset.id });
        else if (!state.dataset && target && !target.version) setEditorAddress();
      }
    }
    renderState();
  } });
  const state = controller.state;
  const inTraining = item => !item.excluded && !item.reference_only;
  const referenceLimitReached = () => state.manifest.images.filter(image => image.reference_only).length >= 4;
  const toggleReference = key => {
    if (busy()) return;
    const item = state.manifest.images.find(image => image.id === key);
    if (!item?.asset_id) return;
    if (item.reference_only) {
      delete item.reference_only;
    } else {
      if (referenceLimitReached()) return;
      item.reference_only = true;
      item.excluded = true;
    }
    item.caption_revision = id();
    delete item.caption_job_id;
    controller.touch("items");
  };
  const loadDataset = async (target, frame = null) => {
    pendingDatasetID = target || ""; pendingFrame = frame;
    if (!await controller.load(target)) return false;
    pendingDatasetID = ""; pendingFrame = null;
    feedback("");
    setEditorAddress(state.dataset ? { dataset: state.dataset.id } : {});
    if (frame) {
      const item = state.manifest.images.find(image => image.id === frame.image && image.asset_id === frame.asset);
      if (!item) {
        page.dispatchEvent(new CustomEvent('lora-stage-request', { detail: 'material' }));
        feedback("Кадр из ссылки удалён или заменён. Открыт рабочий набор без выбора другого кадра.", true);
        return true;
      }
      setEditorAddress({ dataset: state.dataset.id, image: item.id, asset: item.asset_id });
      const opener = cards.get(item.id)?.querySelector("[data-caption-open]");
      opener?.scrollIntoView({ block: "center" });
      page.dispatchEvent(new CustomEvent('lora-stage-request', { detail: 'captions' }));
      inlineCaption?.open(item.id, opener);
    }
    return true;
  };
  const busy = () => Boolean(operation || uploading || captionAction || state.status === "loading");
  const captionJobs = () => captionPoller && captionPoller.state.datasetID === state.dataset?.id ? captionPoller.state.jobs : [];
  const captionActive = () => captionJobs().some(captions.active);
  const epochPlan = (included) => {
    const epochs = epochCount();
    const steps = epochs * included;
    const error = !epochs ? "Введите целое число эпох от 1 до 1000."
      : !included ? "Включите кадры, чтобы рассчитать шаги."
      : steps < minSteps || steps > maxSteps ? `Для этого набора выберите от ${Math.ceil(minSteps / included)} до ${Math.floor(maxSteps / included)} эпох (${minSteps}–${maxSteps} шагов).`
      : "";
    return { epochs, steps, error };
  };
  const editCaption = (key, value) => {
    const item = state.manifest.images.find(image => image.id === key);
    if (!item || !state.ready || operation) return;
    item.caption = value; item.caption_revision = id(); delete item.caption_job_id;
    captionStates.set(key, "Изменено вручную");
    const card = cards.get(key);
    const field = card?.querySelector("textarea");
    if (field) { if (field.value !== value) field.value = value; field.setCustomValidity(""); }
    if (card) card.querySelector("[data-lora-caption-item-status]").textContent = "Изменено вручную";
    refreshCaptionQuality();
    controller.touch();
  };
  const renderState = () => {
    const blocked = busy();
    const dirtyFiles = files.size > 0;
    const messages = { loading: "Загружаем наборы…", empty: "Новый набор", dirty: "Есть несохранённые правки", saving: "Сохраняем…", saved: "Сохранено", error: "Не удалось сохранить", conflict: "Конфликт изменений" };
    find("[data-dataset-status]").textContent = uploading ? "Загружаем изображения…" : state.error || (dirtyFiles ? "Есть незагруженные изображения" : messages[state.status]);
    find("[data-dataset-save-state]").dataset.state = dirtyFiles ? "dirty" : state.status;
    find("[data-dataset-retention]").textContent = state.dataset ? `Хранится до ${new Date(state.dataset.expires_at).toLocaleDateString("ru-RU")}` : "";
    find("[data-dataset-conflict]").hidden = state.status !== "conflict";
    select.disabled = blocked || dirtyFiles;
    for (const button of page.querySelectorAll("[data-dataset-toolbar] button")) button.disabled = blocked;
    const save = find("[data-dataset-save]");
    const retryLoad = !state.ready && state.status === "error";
    if (save.dataset.loadRetry !== String(retryLoad)) {
      save.dataset.loadRetry = String(retryLoad);
      save.title = retryLoad ? "Повторить загрузку" : "Сохранить"; save.setAttribute("aria-label", save.title);
      const mark = document.createElement("i"); mark.dataset.lucide = retryLoad ? "refresh-cw" : "save"; save.replaceChildren(mark);
    }
    find("[data-dataset-new]").disabled ||= dirtyFiles;
    find("[data-dataset-delete]").disabled ||= !state.dataset || dirtyFiles;
    find("[data-dataset-export]").disabled ||= !state.manifest.images.length || dirtyFiles;
    for (const fieldset of form.querySelectorAll("fieldset")) fieldset.disabled = Boolean(operation || !state.ready);
    fileInput.disabled = blocked || !state.ready;
    find("[data-dataset-gallery]").disabled = blocked || !state.ready;
    find("[data-lora-clear-images]").disabled = blocked;
    find("[data-dataset-quality-start]").disabled = blocked || !state.ready || dirtyFiles || qualityInspector?.state.running || !state.manifest.images.some(item => inTraining(item) && item.asset_id);
    find("[data-lora-caption-all]").disabled = blocked || (!captionActive() && (!state.manifest.images.some(inTraining) || dirtyFiles || state.status === "conflict"));
    find("[data-lora-caption-all]").textContent = captionActive() ? "Остановить серию" : "Описать пустые";
    find("[data-lora-caption-assistant]").setAttribute("aria-busy", String(captionActive()));
    const submit = find("[data-lora-submit]");
    const selectedProfile = form.querySelector('[name="profile_id"]:checked');
    const readyProfile = selectedProfile && !selectedProfile.disabled ? selectedProfile : null;
    const checkpointAvailable = readyProfile?.dataset.checkpointProtocol === "1";
    saveCheckpoints.checked = state.manifest.settings.save_checkpoints === true;
    saveCheckpoints.disabled = blocked || !checkpointAvailable;
    const cases = comparisonCases();
    const comparisonAvailable = checkpointAvailable && readyProfile.hasAttribute('data-checkpoint-comparison');
    comparison.hidden = !saveCheckpoints.checked || (!comparisonAvailable && !cases.length);
    comparisonAssistant.disabled = blocked || !comparisonAvailable;
    const missingReference = saveCheckpoints.checked && cases.length > 0 && !state.manifest.images.some(item => item.reference_only);
    pickReference.hidden = !missingReference;
    pickReference.disabled = blocked;
    referenceControls.hidden = !missingReference;
    if (missingReference) {
      const selected = referenceSelect.value;
      const available = state.manifest.images.flatMap((item, index) => item.asset_id ? [new Option(`Кадр ${index + 1}: ${itemName(item)}`, item.id)] : []);
      if (available.length !== referenceSelect.options.length || available.some((option, index) => option.value !== referenceSelect.options[index]?.value || option.text !== referenceSelect.options[index]?.text)) {
        referenceSelect.replaceChildren(...available);
        if (available.some(option => option.value === selected)) referenceSelect.value = selected;
      }
      referenceSelect.disabled = markReference.disabled = blocked || available.length === 0;
    }
    const comparisonMessage = (cases.length || state.manifest.settings.checkpoint_cases?.length) && !comparisonAvailable ? 'Для сравнения выберите совместимый профиль Krea2.'
      : comparisonPrompt.value.trim() && !cases.length ? 'Укажите хотя бы один сид.'
      : cases.length > 4 ? 'Слишком много пар сцена × сид. Оставьте до четырёх пар на версию.'
      : cases.length && !comparisonValid(cases) ? 'Проверьте длину сцен, целые сиды и отсутствие повторов.'
      : missingReference ? (referenceSelect.options.length ? 'Выберите отдельный кадр как эталон. Он не попадёт в обучение.' : 'Загрузите или сохраните кадр, чтобы сделать его эталоном.') : '';
    find('[data-checkpoint-cases-status]').textContent = comparisonMessage;
    find("#checkpoint-unavailable").textContent = checkpointAvailable ? "До трёх промежуточных версий." : "Сохранение промежуточных версий пока недоступно.";
    submit.disabled = blocked || !state.ready || dirtyFiles || captionActive() || (Boolean(state.dataset) && !captionPoller?.state.ready) || state.status === "conflict" || submit.dataset.agentReady !== "true";
    submit.textContent = operation === "train" ? "Подготавливаем обучение…" : "Запустить обучение";
    const included = state.manifest.images.filter(inTraining);
    find('[data-training-summary]').textContent = `${state.manifest.settings.name || 'Новый набор'} · ${plural(included.length)} · ${state.manifest.settings.resolution} px`;
    for (const preset of page.querySelectorAll('[data-training-preset]')) preset.hidden = preset.dataset.trainingPreset !== state.manifest.settings.preset;
    const intensity = find('[data-training-intensity]');
    const selectedPreset = [...page.querySelectorAll('[data-training-preset]')].find(preset => preset.dataset.trainingPreset === state.manifest.settings.preset);
    const trainSteps = !epochMode.checked && stepInput.value ? stepInput.valueAsNumber : Number(selectedPreset?.dataset.trainingSteps);
    intensity.hidden = !included.length || !Number.isFinite(trainSteps) || trainSteps <= 0;
    intensity.textContent = intensity.hidden ? '' : `${trainSteps} шагов · примерно ${new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 1 }).format(trainSteps / included.length)} показов на кадр; фактическое число зависит от группировки размеров.`;
    const plan = epochMode.checked ? epochPlan(included.length) : null;
    if (plan) {
      intensity.hidden = false;
      intensity.textContent = plan.error || `Эпохи: ${plan.epochs} · Шаги: ${plan.steps} · ${plural(included.length)}`;
      submit.disabled ||= Boolean(plan.error);
    }
    epochInput.setAttribute("aria-invalid", String(Boolean(plan?.error && included.length)));
    submit.disabled ||= Boolean(saveCheckpoints.checked && !checkpointAvailable);
    submit.disabled ||= Boolean(saveCheckpoints.checked && comparisonMessage);
    submit.disabled ||= !epochMode.checked && !stepInput.validity.valid;
    find('[data-training-blocked]').textContent = submit.dataset.agentReady !== 'true' ? 'Нет готового профиля обучения.'
      : !readyProfile && !operation ? 'Выберите доступную базовую модель.'
      : saveCheckpoints.checked && !checkpointAvailable ? 'Для сохранения версий выберите профиль с поддержкой чекпойнтов.'
      : saveCheckpoints.checked && comparisonMessage ? comparisonMessage
      : state.status === 'conflict' ? 'Сначала разрешите конфликт изменений набора.'
      : captionActive() ? 'Дождитесь подписей или остановите серию.'
      : dirtyFiles ? 'Сначала сохраните изображения.'
      : !state.ready ? 'Дождитесь загрузки набора.'
      : blocked ? 'Подождите завершения текущей операции.'
      : state.dataset && !captionPoller?.state.ready ? 'Проверяем задания описания.'
      : included.length < 5 || included.length > 100 ? 'Для запуска включите от 5 до 100 изображений на этапе «Подписи».'
      : 'GPU будет выделен по очереди.';
    const latestJobs = captions.latest(captionJobs());
    const atReferenceLimit = referenceLimitReached();
    for (const [key, card] of cards) {
      for (const button of card.querySelectorAll("button")) button.disabled = blocked;
      const describe = card.querySelector("[data-lora-caption-one]");
      const job = latestJobs.get(key);
      const item = state.manifest.images.find((image) => image.id === key);
      const reference = card.querySelector("[data-dataset-reference]");
      reference.disabled ||= !item?.asset_id || (!item.reference_only && atReferenceLimit);
      card.querySelector("[data-dataset-include]").disabled = blocked || Boolean(item?.reference_only);
      describe.disabled ||= !item?.asset_id || (!captions.active(job) && (!inTraining(item) || state.status === "conflict"));
      const label = captions.active(job) ? "Отменить описание кадра" : ["failed", "cancelled"].includes(job?.state) ? "Повторить описание кадра" : "Описать кадр";
      if (describe.getAttribute("aria-label") !== label) {
        describe.title = label; describe.setAttribute("aria-label", label);
        const mark = document.createElement("i"); mark.dataset.lucide = captions.active(job) ? "square" : ["failed", "cancelled"].includes(job?.state) ? "rotate-cw" : "sparkles"; describe.replaceChildren(mark);
      }
    }
    captionPanel?.refresh();
    inlineCaption?.refresh();
    icons();
  };
  const assetFor = (item) => state.assets[item.asset_id] || {};
  const itemName = (item) => files.get(item.id)?.name || assetFor(item).name || "Изображение";
  const captionMessage = (text, error = false) => {
    const target = find("[data-lora-caption-status]"); target.textContent = text; target.classList.toggle("is-error", error);
  };
  const renderItems = () => {
    const qualityState = qualityInspector?.state;
    const review = qualityState && window.AIGatewayLoraQuality.recommendations(state.manifest.images, state.assets, qualityState.results, qualityState.hasRun ? state.manifest.settings : null);
    for (const [key, card] of cards) if (!state.manifest.images.some((item) => item.id === key)) { card.remove(); cards.delete(key); if (urls.has(key)) URL.revokeObjectURL(urls.get(key)); urls.delete(key); }
    const seen = new Set();
    const latestJobs = captions.latest(captionJobs());
    state.manifest.images.forEach((item, index) => {
      let card = cards.get(item.id);
      if (!card) {
        card = node("article", "", "lora-dataset-item"); card.dataset.fileKey = item.id;
        const media = node("div", "", "lora-dataset-media");
        const img = document.createElement("img"); img.loading = "lazy"; img.decoding = "async";
        const openFrame = node("button", ""); openFrame.type = "button"; openFrame.dataset.captionOpen = "";
        openFrame.addEventListener("click", () => inlineCaption?.open(item.id, openFrame));
        openFrame.append(img); media.append(openFrame, node("span", ""));
        const body = node("div", "", "lora-dataset-body");
        const heading = node("div", "", "lora-dataset-heading"); const identity = node("div", ""); identity.append(node("strong", ""), node("small", ""));
        const describe = iconButton("sparkles", "Описать кадр", () => void describeImages([item.id])); describe.dataset.loraCaptionOne = "";
        heading.append(identity, describe);
        const status = node("small", "", "lora-caption-item-status"); status.dataset.loraCaptionItemStatus = "";
        const quality = node("small", "", "dataset-quality-note"); quality.dataset.datasetQualityNote = ""; quality.hidden = true;
        body.append(heading, status, quality);
        const footer = node("footer", "", "dataset-item-actions");
        const enabled = node("label", "", "dataset-include"); const toggle = document.createElement("input"); toggle.type = "checkbox";
        toggle.dataset.datasetInclude = "";
        toggle.addEventListener("change", () => { const current = state.manifest.images.find((image) => image.id === item.id); current.excluded = !toggle.checked; controller.touch("items"); }); enabled.append(toggle, node("span", "В обучении"));
        const controls = node("div", "");
        const reference = iconButton("bookmark", "Эталон для проверки", () => toggleReference(item.id));
        reference.dataset.datasetReference = "";
        reference.append(node("span", "Эталон"));
        controls.append(reference, iconButton("arrow-up", "Переместить выше", () => move(item.id, -1)), iconButton("arrow-down", "Переместить ниже", () => move(item.id, 1)), iconButton("trash-2", "Убрать изображение", () => remove(item.id), "lora-dataset-remove"));
        footer.append(enabled, controls); card.append(media, body, footer); cards.set(item.id, card);
      }
      if (grid.children[index] !== card) grid.insertBefore(card, grid.children[index] || null);
      const asset = assetFor(item); const file = files.get(item.id);
      const image = card.querySelector("img");
      if (file && !urls.has(item.id)) urls.set(item.id, URL.createObjectURL(file));
      const src = urls.get(item.id) || `/api/lora-datasets/assets/${encodeURIComponent(item.asset_id)}`;
      if (image.getAttribute("src") !== src) image.src = src;
      image.alt = `Кадр ${index + 1}: ${itemName(item)}`;
      card.querySelector("[data-caption-open]").setAttribute("aria-label", `Открыть кадр ${index + 1}`);
      card.querySelector("[data-caption-open]").title = `Редактировать кадр ${index + 1}`;
      card.querySelector(".lora-dataset-media > span").textContent = String(index + 1).padStart(2, "0");
      const title = card.querySelector("strong"); title.textContent = itemName(item); title.title = itemName(item);
      card.querySelector(".lora-dataset-heading small").textContent = `${asset.width ? `${asset.width} × ${asset.height} · ` : ""}${formatBytes(file?.size || asset.size_bytes)}`;
      card.querySelector("[data-dataset-include]").checked = inTraining(item);
      card.querySelector("[data-dataset-reference]").setAttribute("aria-pressed", String(Boolean(item.reference_only)));
      card.classList.toggle("is-excluded", !inTraining(item));
      const warnings = [];
      if (!item.asset_id) warnings.push("Фото ещё не сохранено");
      if (asset.sha256 && seen.has(asset.sha256)) warnings.push("Точный дубликат");
      if (asset.sha256) seen.add(asset.sha256);
      if (asset.width && Math.min(asset.width, asset.height) < state.manifest.settings.resolution) warnings.push("Меньше рабочего разрешения");
      if (inTraining(item) && !item.caption.trim() && !state.manifest.settings.global_caption.trim()) warnings.push("Нет подписи");
      const job = latestJobs.get(item.id);
      let jobMessage = "";
      if (captions.active(job)) jobMessage = job.cancel_requested ? "Отменяем описание…" : job.state === "running" ? "Ассистент анализирует этот кадр" : "Описание в очереди";
      else if (job?.state === "completed") jobMessage = item.caption_job_id === job.job_id ? "Описание готово" : "Ответ не применён: кадр или подпись изменены.";
      else if (job?.state === "failed") jobMessage = job.error || "Описание не удалось. Повторите этот кадр.";
      else if (job?.state === "cancelled") jobMessage = "Описание отменено";
      const itemStatus = card.querySelector("[data-lora-caption-item-status]");
      itemStatus.textContent = item.reference_only ? "Эталон · только для сравнения" : jobMessage || captionStates.get(item.id) || warnings.join(" · ") || "Готово к обучению";
      itemStatus.classList.toggle("is-error", job?.state === "failed");
      const qualityNote = card.querySelector("[data-dataset-quality-note]");
      qualityNote.textContent = [review?.faceNotes.get(item.id), ...(review?.warnings.get(item.id) || [])].filter(Boolean).join(" ");
      qualityNote.hidden = !qualityNote.textContent;
    });
    const images = state.manifest.images;
    find("[data-lora-dataset-summary]").hidden = !images.length;
    find("[data-dataset-empty]").hidden = Boolean(images.length);
    find('[data-caption-empty]').hidden = Boolean(images.length);
    find("[data-lora-image-count]").textContent = plural(images.length);
    const total = images.reduce((sum, item) => sum + (files.get(item.id)?.size || assetFor(item).size_bytes || 0), 0);
    const referenceCount = images.filter(item => item.reference_only).length;
    find("[data-lora-image-size]").textContent = `${formatBytes(total)} · В обучении: ${images.filter(inTraining).length}${referenceCount ? " · Эталоны: " + referenceCount : ""}`;
    find("[data-dataset-quality]").hidden = !images.length || !qualityInspector;
    if (qualityState) {
      const status = find("[data-dataset-quality-status]");
      const pending = review.total - review.checked;
      const notes = [...review.warnings.values()].filter(messages => messages.length).length;
      const assessment = (state.manifest.settings.concept_type === "character" ? `Проверка лиц выполнена для ${review.facesChecked} из ${review.total}. ` : "") +
        (notes ? `Кадров с рекомендациями: ${notes}. ` : "");
      status.textContent = qualityState.running ? `Проверяем фото: ${qualityState.processed} из ${qualityState.total}.`
        : qualityState.error ? `${qualityState.error} Проверено: ${review.checked} из ${review.total}. Повтор продолжит с непроверенных фото.`
        : !qualityState.hasRun ? "Проверка необязательна. Все кадры остаются в наборе."
        : `${qualityState.cancelled ? "Проверка остановлена. " : ""}Проверено: ${review.checked} из ${review.total}. ${pending ? `Осталось проверить: ${pending}. ` : ""}${assessment}Все кадры остаются в наборе.`;
      status.classList.toggle("is-error", Boolean(qualityState.error));
      find("[data-dataset-quality-cancel]").hidden = !qualityState.running;
      find("[data-dataset-quality-background]").hidden = !review.background;
    }
    icons(); renderState();
  };
  const move = (key, offset) => {
    if (busy()) return;
    const images = state.manifest.images; const index = images.findIndex((item) => item.id === key); const target = index + offset;
    if (target < 0 || target >= images.length) return;
    [images[index], images[target]] = [images[target], images[index]]; controller.touch("items");
    cards.get(key)?.querySelector(`[aria-label="${offset < 0 ? "Переместить выше" : "Переместить ниже"}"]`)?.focus();
  };
  const remove = (key) => {
    if (busy()) return;
    const item = state.manifest.images.find((image) => image.id === key);
    if (item?.caption && !window.confirm("Убрать изображение вместе с его подписью из этого набора?")) return;
    files.delete(key); captionStates.delete(key); state.manifest.images = state.manifest.images.filter((image) => image.id !== key); controller.touch("items");
  };
  const uploadFiles = async () => {
    if (uploading || !files.size) return;
    uploading = true; renderState();
    try {
      const datasetID = await controller.ensure(); if (!datasetID) return;
      for (const [key, file] of files) {
        const item = state.manifest.images.find((image) => image.id === key); if (!item) { files.delete(key); continue; }
        try {
          const body = new FormData(); body.append("image", file, file.name);
          const result = await request(`/${datasetID}/assets`, "POST", body);
          item.asset_id = result.asset.id; state.assets[result.asset.id] = result.asset; files.delete(key); captionStates.delete(key);
          controller.touch("items"); if (!await controller.flush()) break;
        } catch (error) { captionStates.set(key, error.message); feedback(`${file.name}: ${error.message}`, true); break; }
      }
    } finally { uploading = false; renderItems(); }
  };
  const addFiles = async (incoming) => {
    if (busy()) return;
    const accepted = [...incoming];
    if (state.manifest.images.length + accepted.length > 100) { feedback("В одном наборе может быть не больше 100 изображений.", true); return; }
    const currentBytes = state.manifest.images.reduce((sum, item) => sum + (files.get(item.id)?.size || assetFor(item).size_bytes || 0), 0);
    if (currentBytes + accepted.reduce((sum, file) => sum + file.size, 0) > 512 * 1048576) { feedback("Набор превышает 512 МБ.", true); return; }
    for (const file of accepted) {
      if (!["image/png", "image/jpeg", "image/webp"].includes(file.type) || file.size > 24 * 1048576) { feedback(`${file.name}: нужен PNG, JPG или WebP до 24 МБ.`, true); continue; }
      const key = id(); files.set(key, file); state.manifest.images.push({ id: key, asset_id: "", caption: "", excluded: false });
    }
    controller.touch("items"); await uploadFiles();
  };
  const safely = async (kind, work) => {
    if (busy()) return;
    operation = kind; renderState();
    try { await work(); } catch (error) { feedback(error.message || "Не удалось выполнить действие.", true); }
    finally { operation = ""; applyCaptionResults(); renderState(); }
  };
  const flush = async () => {
    if (files.size) { feedback("Сначала повторите загрузку фотографий кнопкой сохранения или уберите их из набора.", true); return false; }
    return controller.flush();
  };
  const download = async (suffix) => {
    const link = document.createElement("a"); link.href = `/api/lora-datasets${suffix}/export`; link.download = "dataset.zip";
    document.body.append(link); link.click(); link.remove();
  };
  const openDialog = (title) => {
    find("[data-dataset-dialog-title]").textContent = title;
    dialogContent.replaceChildren(); const status = node("p", "Загрузка…", "dataset-dialog-status"); status.dataset.dialogStatus = ""; status.setAttribute("role", "status"); dialogContent.append(status);
    if (!dialog.open) dialog.showModal();
    return ++dialogEpoch;
  };
  const showVersions = async (all = false, selectedID = "") => {
    const epoch = openDialog(selectedID ? "Исходная версия обучения" : "Версии набора");
    try {
      const result = selectedID ? { versions: [(await request(`/versions/${encodeURIComponent(selectedID)}`)).version] }
        : await request(`/versions${!all && state.dataset ? `?dataset_id=${state.dataset.id}` : ""}`);
      if (epoch !== dialogEpoch) return;
      feedback("");
      const status = dialogContent.firstElementChild; status.textContent = selectedID
        ? "Это сохранённый набор на момент запуска. Копию можно исправить перед новым обучением; текущее обучение и рабочие наборы не изменятся."
        : "Версии хранятся 30 дней. Используемые обучением сохраняются до удаления его записи.";
      if (!selectedID) {
        const toolbar = node("div", "", "dataset-version-tools");
        const filter = document.createElement("select"); filter.setAttribute("aria-label", "Наборы в истории версий");
        filter.append(new Option("Этот набор", "current"), new Option("Все наборы", "all")); filter.value = all || !state.dataset ? "all" : "current";
        filter.addEventListener("change", () => void showVersions(filter.value === "all"));
        const save = node("button", "Зафиксировать версию"); save.type = "button"; save.disabled = !state.manifest.images.length;
        save.addEventListener("click", () => void safely("version", async () => { if (!await flush()) return; await request(`/${state.dataset.id}/versions`, "POST", { revision: state.dataset.revision }); await showVersions(all); }));
        toolbar.append(filter, save); dialogContent.append(toolbar);
      }
      if (!result.versions.length) dialogContent.append(node("p", "Сохранённых версий пока нет.", "dataset-empty"));
      for (const version of result.versions) {
        const row = node("div", "", "dataset-version-row"); row.dataset.versionId = version.id; const info = node("div", "");
        info.append(node("strong", version.name || "Без названия"), node("small", `${new Date(version.created_at).toLocaleString("ru-RU")} · ${plural(version.image_count)}`), node("small", `Хранится до ${new Date(version.expires_at).toLocaleDateString("ru-RU")} или пока связана с обучением`));
        const actions = node("div", ""); const restore = node("button", "Восстановить копию", "ghost"); restore.type = "button";
        restore.addEventListener("click", () => void safely("restore", async () => { if (!await flush()) return; const restored = await request(`/versions/${version.id}/restore`, "POST", {}); controller.apply(restored); setEditorAddress({ dataset: restored.dataset.id }); await controller.refreshList(); dialog.close(); page.dispatchEvent(new Event('lora-workspace-reset')); feedback("Версия восстановлена в отдельный набор. Проверьте параметры перед запуском обучения."); }));
        actions.append(restore, iconButton("download", "Скачать версию ZIP", () => void download(`/versions/${version.id}`)));
        if (!selectedID) actions.append(iconButton("trash-2", "Удалить версию", () => void safely("delete-version", async () => {
          if (!window.confirm("Удалить эту сохранённую версию? Рабочий набор останется.")) return;
          await request(`/versions/${version.id}/delete`, "POST", {}); await showVersions(all);
        })));
        row.append(info, actions); dialogContent.append(row);
      }
      icons();
    } catch (error) {
      if (epoch !== dialogEpoch) return;
      feedback(error.status === 404 ? "Исходная версия больше недоступна. Рабочие наборы не изменены." : error.message, true);
      if (selectedID && error.status !== 404) {
        const retry = node("button", "Проверить снова", "ghost"); retry.type = "button";
        retry.addEventListener("click", () => void showVersions(false, selectedID)); dialogContent.append(retry);
      }
    }
  };
  const showGallery = async () => {
    const epoch = openDialog("Из моих генераций");
    try {
      const result = await request("/gallery");
      if (epoch !== dialogEpoch) return;
      dialogContent.firstElementChild.textContent = result.images.length ? "" : "Сохранённых фотографий пока нет.";
      const list = node("div", "", "dataset-gallery-grid"); dialogContent.append(list);
      for (const image of result.images) {
        const button = node("button", image.sensitive ? "Показать фото" : "", "ghost dataset-gallery-item"); button.type = "button";
        let revealed = !image.sensitive;
        const reveal = () => { const preview = document.createElement("img"); preview.src = image.url; preview.alt = ""; preview.loading = "lazy"; button.replaceChildren(preview, node("span", image.filename)); button.setAttribute("aria-label", `Добавить ${image.filename}`); };
        if (revealed) reveal();
        button.addEventListener("click", () => { if (!revealed) { revealed = true; reveal(); return; } void safely("reuse", async () => {
          if (state.manifest.images.length >= 100) throw new Error("В наборе уже 100 изображений.");
          const datasetID = await controller.ensure(); if (!datasetID) return;
          const result = await request(`/${datasetID}/reuse`, "POST", { media_id: image.id }); state.assets[result.asset.id] = result.asset;
          state.manifest.images.push({ id: id(), asset_id: result.asset.id, caption: "", excluded: false }); controller.touch("items"); await controller.flush(); button.disabled = true; button.classList.add("is-selected");
          dialogContent.firstElementChild.textContent = `Добавлено: ${image.filename}`;
        }); });
        list.append(button);
      }
    } catch (error) { if (epoch === dialogEpoch) feedback(error.message, true); }
  };
  const applyCaptionResults = () => {
    if (!state.ready || busy() || state.status === "conflict") return;
    if (captions.reconcile(state.manifest, captionJobs(), id)) controller.touch("items");
  };
  const renderCaptionSummary = () => {
    const queue = captionPoller.state;
    if (queue.error) { captionMessage(`Не удалось проверить описания. Повтор через ${queue.retrySeconds} сек.`, true); return; }
    const jobs = [...captions.latest(captionJobs()).values()].filter((job) => state.manifest.images.some((item) => item.id === job.image_id));
    if (!jobs.length) { captionMessage(state.manifest.images.length ? `Пустых подписей: ${state.manifest.images.filter(item => inTraining(item) && !item.caption.trim()).length}.` : "Добавьте изображения и укажите триггер."); return; }
    const completed = jobs.filter((job) => job.state === "completed").length;
    const waiting = jobs.filter(captions.active).length;
    const failed = jobs.filter((job) => job.state === "failed").length;
    const cancelled = jobs.filter((job) => job.state === "cancelled").length;
    const current = jobs.find(job => job.state === "running");
    const currentIndex = current ? state.manifest.images.findIndex(item => item.id === current.image_id) + 1 : 0;
    const skipped = state.manifest.images.filter(item => !inTraining(item) || (item.caption.trim() && !jobs.some(job => job.image_id === item.id))).length;
    const unapplied = jobs.filter(job => job.state === "completed" && state.manifest.images.find(item => item.id === job.image_id)?.caption_job_id !== job.job_id).length;
    captionMessage(`Готово ${completed} из ${jobs.length}.${currentIndex ? ` Анализируется кадр ${currentIndex}.` : ""}${waiting ? ` В работе и очереди: ${waiting}.` : ""}${failed ? ` Ошибок: ${failed}. Повторите нужный кадр.` : ""}${cancelled ? ` Отменено: ${cancelled}.` : ""}${skipped ? ` Пропущено заполненных или исключённых: ${skipped}.` : ""}${unapplied ? ` Ответов не применено: ${unapplied}.` : ""}`, Boolean(failed));
  };
  captionPoller = captions.createPoller({
    request: (datasetID, signal) => request(`/${datasetID}/captions`, "GET", undefined, { signal }),
    onChange: () => { applyCaptionResults(); renderItems(); renderCaptionSummary(); },
  });
  if (window.AIGatewayLoraQuality) qualityInspector = window.AIGatewayLoraQuality.createInspector({
    request: (assetID, signal, concept) => request(`/assets/${encodeURIComponent(assetID)}/quality`, "POST", {}, { signal, headers: concept === "character" ? { "X-Dataset-Concept": "character" } : {} }),
    onChange: () => renderItems(),
  });
  const captionJobAction = async (job, action) => {
    const response = await fetch(`/api/lora-training/caption/${encodeURIComponent(job.job_id)}/${action}`, {
      method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "X-CSRF-Token": csrf }, signal: AbortSignal.timeout(60000),
    });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(payload.error || `Сервис ответил HTTP ${response.status}.`);
    return payload;
  };
  const describeImages = async (keys, onlyEmpty = false, cancelSeries = false) => {
    if (busy() || files.size) return;
    feedback("");
    const one = keys.length === 1 && !onlyEmpty ? captions.latest(captionJobs()).get(keys[0]) : null;
    const cancelling = cancelSeries || captions.active(one);
    if (!cancelling) {
      const trigger = state.manifest.settings.trigger_word.trim();
      if (trigger.length < 2 || trigger.length > 80) { captionMessage("Сначала укажите триггер длиной 2–80 символов.", true); form.querySelector('[name="trigger_word"]').focus(); return; }
      if (!keys.length) { captionMessage("Пустых подписей нет."); return; }
    }
    captionAction = true; renderState();
    try {
      if (cancelSeries) await request(`/${state.dataset.id}/captions`, "POST", { cancel: true });
      else if (captions.active(one)) await captionJobAction(one, "cancel");
      else {
        if (!await flush()) return;
        const item = state.manifest.images.find((image) => image.id === keys[0]);
        if (one && ["failed", "cancelled"].includes(one.state) && captions.matches(state.manifest, item, one)) await captionJobAction(one, "retry");
        else await request(`/${state.dataset.id}/captions`, "POST", { revision: state.dataset.revision, image_ids: keys, only_empty: onlyEmpty });
      }
      await captionPoller.refresh();
    } catch (error) {
      feedback(`${error.message} Состояние заданий будет проверено повторно.`, true);
      await captionPoller.refresh();
    } finally { captionAction = false; applyCaptionResults(); renderItems(); renderCaptionSummary(); }
  };
  const captionRoot = find("[data-caption-panel]");
  const captionOptions = {
    view: key => {
      const items = state.manifest.images.map(item => ({ ...item, name: itemName(item), src: urls.get(item.id) || `/api/lora-datasets/assets/${encodeURIComponent(item.asset_id)}` }));
      const item = items.find(value => value.id === key);
      const card = cards.get(key);
      const job = captions.latest(captionJobs()).get(key);
      const action = card?.querySelector("[data-lora-caption-one]");
      const trigger = state.manifest.settings.trigger_word.trim();
      const triggerMissing = trigger.length < 2 || trigger.length > 80;
      return {
        items, trigger, editable: state.ready && !operation, canChangeItems: state.ready && !busy(), referenceLimitReached: referenceLimitReached(),
        error: find("[data-dataset-feedback]").classList.contains("is-error") ? find("[data-dataset-feedback]").textContent : "",
        canSave: state.ready && !busy() && state.status !== "conflict",
        saveState: find("[data-dataset-status]").textContent, saveError: ["error", "conflict"].includes(state.status),
        item: item && {
          ...item, meta: `${card?.querySelector(".lora-dataset-heading small")?.textContent || ""}${item.reference_only ? " · Эталон" : item.excluded ? " · Исключён из обучения" : ""}`,
          status: triggerMissing && !captions.active(job) ? "Укажите триггер в настройках набора." : card?.querySelector("[data-lora-caption-item-status]")?.textContent || "",
          statusError: job?.state === "failed", active: Boolean(captions.active(job)),
          quality: card?.querySelector('[data-dataset-quality-note]')?.textContent || '',
          actionLabel: !job && item.caption.trim() ? "Описать заново" : action?.getAttribute("aria-label") || "Описать кадр",
          actionDisabled: (action?.disabled ?? true) || (triggerMissing && !captions.active(job)),
        },
      };
    },
    edit: editCaption,
    describe: key => describeImages([key]),
    save: () => controller.flush(),
  };
  if (captionRoot && window.AIGatewayLoraCaptionPanel) {
    captionPanel = window.AIGatewayLoraCaptionPanel.create({ ...captionOptions, root: captionRoot, onSelect: key => inlineCaption?.open(key) });
    inlineCaption = window.AIGatewayLoraCaptionPanel.create({ ...captionOptions, root: find('[data-caption-inline]'), inline: true,
      enlarge: (key, source) => captionPanel.open(key, source),
      include: (key, enabled) => { if (busy()) return; const item = state.manifest.images.find(image => image.id === key); if (item && !item.reference_only) { item.excluded = !enabled; controller.touch('items'); } },
      move, remove, toggleReference,
      onSelect: key => { for (const [id, card] of cards) card.querySelector('[data-caption-open]').setAttribute('aria-pressed', String(id === key)); },
    });
  }
  fileInput.addEventListener("change", () => { const incoming = [...fileInput.files]; fileInput.value = ""; void addFiles(incoming); });
  const dropzone = find("[data-lora-dropzone]");
  for (const eventName of ["dragenter", "dragover", "dragleave", "drop"]) dropzone.addEventListener(eventName, (event) => { event.preventDefault(); dropzone.classList.toggle("is-dragging", eventName === "dragenter" || eventName === "dragover"); if (eventName === "drop") void addFiles(event.dataTransfer?.files || []); });
  form.addEventListener("input", (event) => {
    if (!fields.includes(event.target.name)) return;
    if (["trigger_word", "concept_type"].includes(event.target.name)) for (const item of state.manifest.images) { item.caption_revision = id(); delete item.caption_job_id; }
    if (event.target.name === "output_name") outputEdited = Boolean(event.target.value);
    if (event.target.name === "trigger_word") triggerEdited = true;
    if (event.target.name === "name" && !outputEdited) {
      const from = "а б в г д е ё ж з и й к л м н о п р с т у ф х ц ч ш щ ъ ы ь э ю я".split(" "); const to = "a b v g d e e zh z i y k l m n o p r s t u f h ts ch sh sch _ y _ e yu ya".split(" ");
      form.querySelector('[name="output_name"]').value = event.target.value.toLowerCase().split("").map((letter) => from.includes(letter) ? to[from.indexOf(letter)] : letter).join("").replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "").slice(0, 64);
    }
    if (event.target.name === "name" && !triggerEdited &&
        state.manifest.images.every(item => !item.caption && !item.caption_job_id)) {
      previousTrigger = form.elements.output_name.value;
      form.elements.trigger_word.value = previousTrigger;
    }
    Object.assign(state.manifest.settings, settings()); controller.touch();
    if (["concept_type", "global_caption", "trigger_word"].includes(event.target.name)) refreshCaptionQuality();
  });
  form.addEventListener("change", (event) => {
    if (!fields.includes(event.target.name)) return;
    Object.assign(state.manifest.settings, settings());
    if (event.target.name === "trigger_word") {
      const next = state.manifest.settings.trigger_word.trim();
      if (next && previousTrigger && next !== previousTrigger) for (const item of state.manifest.images) {
        const value = item.caption.trim(); const boundary = value.slice(previousTrigger.length, previousTrigger.length + 1);
        if (value.slice(0, previousTrigger.length).toLowerCase() === previousTrigger.toLowerCase() && (!boundary || /[\s,.;:!?-]/u.test(boundary))) { item.caption = `${next}${value.slice(previousTrigger.length)}`; item.caption_revision = id(); delete item.caption_job_id; }
      }
      previousTrigger = next;
    }
    controller.touch("items");
  });
  select.addEventListener("change", () => { const target = select.value; select.value = state.dataset?.id || ""; void safely("switch", async () => { if (((!state.ready && !state.dirty) || await flush()) && await loadDataset(target)) page.dispatchEvent(new Event('lora-workspace-reset')); }); });
  find("[data-dataset-new]").addEventListener("click", () => void safely("new", async () => { if ((!state.ready && !state.dirty) || await flush()) { controller.startNew(); pendingDatasetID = ""; pendingFrame = null; setEditorAddress(); page.dispatchEvent(new Event('lora-workspace-reset')); } }));
  find("[data-dataset-save]").addEventListener("click", async () => { if (!state.ready) { await loadDataset(pendingDatasetID || state.dataset?.id, pendingFrame); return; } await uploadFiles(); await controller.flush(); });
  find("[data-dataset-delete]").addEventListener("click", () => void safely("delete", async () => {
    if (!await flush() || !window.confirm("Удалить рабочий набор? Сохранённые версии и уже запущенное обучение останутся.")) return;
    await request(`/${state.dataset.id}/delete`, "POST", { revision: state.dataset.revision }); controller.startNew(); await controller.refreshList(); page.dispatchEvent(new Event('lora-workspace-reset')); feedback("Рабочий набор удалён.");
  }));
  find("[data-dataset-versions]").addEventListener("click", () => void showVersions());
  find("[data-dataset-gallery]").addEventListener("click", () => void showGallery());
  find("[data-dataset-dialog-close]").addEventListener("click", () => dialog.close());
  dialog.addEventListener("close", () => {
    dialogEpoch += 1;
    if (new URL(window.location.href).searchParams.has("version")) setEditorAddress(state.dataset ? { dataset: state.dataset.id } : {});
  });
  find("[data-dataset-export]").addEventListener("click", () => void safely("export", async () => { if (await flush()) await download(`/${state.dataset.id}`); }));
  find("[data-dataset-import]").addEventListener("click", () => find("[data-dataset-zip]").click());
  find("[data-dataset-zip]").addEventListener("change", (event) => { const file = event.target.files[0]; event.target.value = ""; if (!file) return; void safely("import", async () => {
    if (!await flush() || (state.manifest.images.length && !window.confirm("Заменить кадры и подписи текущего набора содержимым ZIP?"))) return;
    const datasetID = await controller.ensure(); if (!datasetID) return;
    const body = new FormData(); body.append("archive", file);
    controller.apply(await request(`/${datasetID}/import`, "POST", body, { headers: { "X-Dataset-Revision": String(state.dataset.revision) } })); await controller.refreshList(); feedback("Набор импортирован.");
  }); });
  find("[data-dataset-reload]").addEventListener("click", () => { if (window.confirm("Отбросить несохранённые правки и загрузить набор с сервера?")) void loadDataset(pendingDatasetID || state.dataset?.id, pendingFrame); });
  find("[data-dataset-fork]").addEventListener("click", () => { controller.startNew({ preserve: true }); void controller.flush(); });
  find("[data-lora-clear-images]").addEventListener("click", () => { if (!window.confirm("Убрать все изображения и подписи из этого набора?")) return; files.clear(); state.manifest.images = []; controller.touch("items"); });
  find("[data-lora-caption-all]").addEventListener("click", () => void describeImages(state.manifest.images.filter(item => inTraining(item) && !item.caption.trim()).map(item => item.id), true, captionActive()));
  find("[data-dataset-quality-start]").addEventListener("click", () => { if (!busy() && !files.size) void qualityInspector?.run(state.manifest.images, state.assets, state.manifest.settings.concept_type); });
  find("[data-dataset-quality-cancel]").addEventListener("click", () => qualityInspector?.cancel());
  pickReference.addEventListener("click", () => {
    if (!referenceSelect.options.length) {
      page.dispatchEvent(new CustomEvent('lora-stage-request', { detail: 'material' }));
      find('[data-lora-dropzone]').scrollIntoView({ block: 'center' });
      return;
    }
    comparison.open = true;
    referenceSelect.scrollIntoView({ block: 'center' });
    referenceSelect.focus({ preventScroll: true });
  });
  markReference.addEventListener("click", () => toggleReference(referenceSelect.value));
  comparisonAssistant.addEventListener("click", () => void safely("comparison-prompt", async () => {
    comparison.open = true;
    comparisonStatus.classList.remove("is-error");
    comparisonStatus.textContent = "Промпт-ассистент готовит общий промпт…";
    try {
    const seeds = comparisonSeeds.filter(input => input.value !== "").map(input => ({ prompt: "test", seed: input.value }));
    if (!seeds.length || !comparisonValid(seeds)) throw new Error("Укажите от одного до четырёх разных сидов.");
    const trigger = String(form.elements.trigger_word.value || "").trim();
    if (!trigger) throw new Error("Сначала укажите триггер LoRA.");
    const concept = String(form.elements.concept_type.value || "");
    const description = String(form.elements.global_caption.value || "").trim();
    const scene = concept === "character" ? "A clear eye-level portrait of the character, face unobstructed, in soft daylight, with a blue umbrella and a pale brick wall in the background." : "The subject prominently framed in soft daylight, next to a blue umbrella, with a pale brick wall in the background.";
    const prompt = `${trigger}, ${comparisonDraft.value.trim() || scene}${description ? ` Subject details: ${description.slice(0, 600)}.` : ""}`;
    const body = new URLSearchParams({ csrf, template_id: "text-to-image", generation_workflow: "photoflow-krea2", assistant_think: "false", prompt });
    const response = await fetch("/generate/prompt-assistant", { method: "POST", body, credentials: "same-origin", cache: "no-store", redirect: "error" });
    const result = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(result.error || "Не удалось составить промпт для сравнения.");
    const common = typeof result.prompt === "string" ? result.prompt.replace(/\s+/g, " ").trim() : "";
    if (!common || new TextEncoder().encode(common).length > 3600) throw new Error("Ассистент вернул пустой или слишком длинный промпт.");
    comparisonPrompt.value = [comparisonPrompt.value.trim(), common].filter(Boolean).join("\n");
    comparisonPrompt.dispatchEvent(new Event('input', {bubbles:true}));
    comparisonStatus.textContent = "Сцена добавлена.";
    } catch (error) {
      comparisonStatus.classList.add("is-error");
      comparisonStatus.textContent = error.message || "Не удалось составить промпт для сравнения.";
    }
  }));
  form.addEventListener("input", (event) => {
    if (event.target === saveCheckpoints) {
      if (saveCheckpoints.checked) {
        state.manifest.settings.save_checkpoints = true;
        const cases = comparisonCases();
        if (cases.length && comparisonValid(cases)) state.manifest.settings.checkpoint_cases = cases;
      } else {
        delete state.manifest.settings.save_checkpoints;
        delete state.manifest.settings.checkpoint_cases;
      }
      controller.touch();
      return;
    }
    if (comparisonSeeds.includes(event.target) || event.target === comparisonPrompt) {
      useSceneMatrix();
      const cases = comparisonCases();
      if (comparisonValid(cases)) {
        if (cases.length) state.manifest.settings.checkpoint_cases = cases;
        else delete state.manifest.settings.checkpoint_cases;
        controller.touch();
      } else renderState();
      return;
    }
    if (event.target.name !== "training_duration" && event.target !== epochInput && event.target !== stepInput) return;
    syncDuration();
    const current = state.manifest.settings;
    if (!epochMode.checked) {
      if (!stepInput.validity.valid) { renderState(); return; }
      delete current.epochs;
      if (stepInput.value) current.steps = stepInput.valueAsNumber;
      else delete current.steps;
    } else {
      const epochs = epochCount();
      if (!epochs && event.target === epochInput) { renderState(); return; }
      delete current.steps;
      current.epochs = epochs || defaultEpochs;
      if (!epochs) epochInput.value = defaultEpochs;
    }
    current.training_duration = epochMode.checked ? 'epochs' : 'steps';
    controller.touch();
  });
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    if (busy()) return;
    if (saveCheckpoints.checked && find('[data-checkpoint-cases-status]').textContent) {
      feedback(find('[data-checkpoint-cases-status]').textContent, true); return;
    }
    if (!epochMode.checked && !stepInput.reportValidity()) return;
    if (epochMode.checked) {
      const { error } = epochPlan(state.manifest.images.filter(inTraining).length);
      if (error) { feedback(error, true); epochInput.focus(); return; }
    }
    if (!form.querySelector('[name="profile_id"]:checked:not(:disabled)')) {
      page.dispatchEvent(new CustomEvent('lora-stage-request', { detail: 'training' }));
      form.querySelector('[name="profile_id"]:not(:disabled)')?.focus();
      feedback('Выберите доступную базовую модель.', true); return;
    }
    void safely("train", async () => {
    if (state.dataset && !captionPoller.state.ready) throw new Error("Дождитесь проверки заданий описания.");
    if (captionActive()) throw new Error("Дождитесь описаний или остановите серию перед обучением.");
    if (!await flush()) return;
    const included = state.manifest.images.filter(inTraining);
    if (included.length < 5 || included.length > 100) { page.dispatchEvent(new CustomEvent('lora-stage-request', { detail: 'captions' })); throw new Error("Включите от 5 до 100 изображений для обучения."); }
    const missing = included.find((item) => !item.caption.trim() && !state.manifest.settings.global_caption.trim());
    if (missing) { page.dispatchEvent(new CustomEvent('lora-stage-request', { detail: 'captions' })); inlineCaption?.open(missing.id); find('[data-caption-inline] [data-caption-text]')?.focus(); throw new Error("Добавьте подпись каждому включённому кадру или общее описание."); }
    const enabled = find('[data-auto-plan-enabled]');
    const limit = find('[data-auto-plan-limit]');
    const result = await request(`/${state.dataset.id}/train`, "POST", { revision: state.dataset.revision, auto_verification: enabled?.checked ? { image_limit: Number(limit.value), prompt: autoPrompt.value, seed: String(autoSeed.valueAsNumber) } : null });
    feedback("Обучение поставлено в очередь. Набор сохранён отдельной версией."); page.dispatchEvent(new CustomEvent("lora-training-created", { detail: result.job }));
  }); });
  window.addEventListener("online", () => void captionPoller.refresh());
  document.addEventListener("visibilitychange", () => { if (!document.hidden) void captionPoller.refresh(); });
  window.addEventListener("pageshow", (event) => {
    if (!event.persisted) return;
    urls.clear(); captionPoller.resume();
    if (!state.ready) { void loadDataset(pendingDatasetID || state.dataset?.id, pendingFrame); return; }
    renderItems(); if (state.dirty) void controller.flush();
  });
  window.addEventListener("beforeunload", (event) => { if (state.dirty || files.size || uploading) { event.preventDefault(); event.returnValue = ""; } });
  window.addEventListener("pagehide", () => { controller.dispose(); captionPoller.dispose(); qualityInspector?.cancel(); for (const url of urls.values()) URL.revokeObjectURL(url); });
  const initialize = async () => {
    const choices = initialTarget || startEmpty ? controller.refreshList().catch(error => feedback(error.message, true)) : null;
    if (initialTarget?.invalid) {
      controller.startNew(); feedback("Некорректный адрес набора. Выберите набор из списка или создайте новый.", true);
    } else if (initialTarget?.version) {
      controller.startNew(); await showVersions(false, initialTarget.version);
    } else if (startEmpty) {
      controller.startNew(); setEditorAddress();
    } else {
      await loadDataset(initialTarget?.dataset, initialTarget?.image ? initialTarget : null);
    }
    await choices;
  };
  icons(); void initialize();
})();
