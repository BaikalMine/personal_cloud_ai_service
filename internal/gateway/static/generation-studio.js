(function (host) {
  const activeImageLimit = ({ requiresImage, allowsImages, maximum, videoMode, isVideo }) => {
    if (!requiresImage && !allowsImages) return 0;
    const limit = Math.max(0, Math.min(10, Number(maximum) || 0));
    return isVideo && videoMode === "frames" ? Math.min(2, limit) : limit;
  };
  const chooseModel = (models, defaultID) => models.find(model => model.value && model.value === defaultID && !model.disabled && !model.hidden)
    || models.find(model => model.value && !model.disabled && !model.hidden);
  const settingChanges = (before, after) => Object.keys(after).filter(name => before[name] && before[name].value !== after[name].value)
    .map(name => ({ name, label: after[name].label, before: before[name].value, after: after[name].value }));
  const compactModelLabel = label => {
    const original = String(label || "");
    const filename = /[/\\_]|\.safetensors\b/i.test(original);
    let name = original.split(/\s*[/\\]\s*/).at(-1).replace(/\.safetensors\b/ig, "");
    if (filename) name = name.replace(/([a-z])([A-Z])/g, "$1 $2");
    name = name.replace(/_+/g, " ").replace(/\s+/g, " ").trim();
    return name.replace(/\b(?:bf16|fp(?:8|16|32)|int(?:4|8))\b/ig, part => part.toUpperCase())
      .replace(/^\p{Ll}/u, part => part.toUpperCase());
  };
  const fragmentBounds = (start, duration, mediaDuration) => {
    const total = Number(mediaDuration);
    if (!Number.isFinite(total) || total <= 0) return null;
    const offset = Number(String(start).replace(",", ".")) || 0;
    const from = Math.max(0, Math.min(total, offset < 0 ? total + offset : offset));
    return { start: from, end: Math.min(total, from + Math.max(0, Number(String(duration).replace(",", ".")) || 0)) };
  };
  function bindReferencePlayer({ media, button, status, start, duration, fallback, urlAPI = host.URL }) {
    if (!media) return null;
    let objectURL = "";
    let fragmentEnd = null;
    let revision = 0, fallbackAttempted = false, fallbackFailed = false, pending = null, sourceDuration = null;
    let sourceSize = null;
    const pause = () => { media.pause(); fragmentEnd = null; };
    const clear = () => {
      revision += 1;
      pending?.abort(); pending = null;
      fallbackAttempted = fallbackFailed = false;
      sourceDuration = null;
      sourceSize = null;
      pause();
      media.removeAttribute("src");
      media.load();
      if (objectURL) urlAPI.revokeObjectURL(objectURL);
      objectURL = "";
      if (button) button.disabled = true;
      if (status) status.textContent = "";
    };
    const recover = async () => {
      if (!fallback || fallbackAttempted || !media.getAttribute("src")) return false;
      const expected = revision;
      fallbackAttempted = true; fallbackFailed = false;
      pending = new AbortController();
      const controller = pending;
      pause();
      if (button) button.disabled = true;
      if (status) status.textContent = "Подготавливаем совместимое превью...";
      try {
        const result = await fallback({ signal: controller.signal });
        if (revision !== expected || controller.signal.aborted) return true;
        if (objectURL) urlAPI.revokeObjectURL(objectURL);
        objectURL = urlAPI.createObjectURL(result.blob);
        sourceDuration = Number(result.duration) > 0 ? Number(result.duration) : Number.isFinite(media.duration) ? media.duration : null;
        sourceSize = result.width > 0 && result.height > 0 ? { width: result.width, height: result.height } : null;
        media.src = objectURL;
        if (status) status.textContent = sourceDuration > 30 ? "Совместимое превью · первые 30 секунд" : "Совместимое превью";
      } catch (error) {
        if (revision !== expected || controller.signal.aborted) return true;
        fallbackFailed = true;
        if (button) button.disabled = false;
        if (status) status.textContent = error?.message || "Не удалось подготовить предпросмотр. Повторите попытку.";
      } finally { if (pending === controller) pending = null; }
      return true;
    };
    media.addEventListener("loadedmetadata", () => { if (button) button.disabled = !Number.isFinite(media.duration) || media.duration <= 0; });
    media.addEventListener("loadeddata", () => { if (fallback && media.videoWidth === 0) recover(); });
    media.addEventListener("error", () => {
      if (!media.getAttribute("src")) return;
      if (fallback && !fallbackAttempted) { recover(); return; }
      pause();
      if (button) button.disabled = true;
      if (status) status.textContent = "Браузер не воспроизводит этот файл. Для проверки нужен совместимый предпросмотр.";
    });
    media.addEventListener("timeupdate", () => { if (fragmentEnd !== null && media.currentTime >= fragmentEnd) pause(); });
    media.addEventListener("pause", () => { fragmentEnd = null; });
    button?.addEventListener("click", async () => {
      if (fallbackFailed) { fallbackAttempted = false; await recover(); return; }
      const bounds = fragmentBounds(start(), duration(), media.duration);
      if (!bounds || bounds.end <= bounds.start) {
        if (status) status.textContent = "Начало фрагмента находится за пределами файла.";
        return;
      }
      if (status) status.textContent = "";
      media.currentTime = bounds.start;
      fragmentEnd = bounds.end;
      try { await media.play(); } catch (_) {
        fragmentEnd = null;
        if (status) status.textContent = "Не удалось начать воспроизведение. Попробуйте кнопку плеера.";
      }
    });
    return { clear, pause, get sourceDuration() { return sourceDuration; }, get sourceSize() {
      return sourceSize || (media.readyState >= 1 ? { width: media.videoWidth, height: media.videoHeight } : null);
    }, setSource(source) {
      clear();
      if (!source) return;
      try {
        if (typeof source !== "string") objectURL = urlAPI.createObjectURL(source);
        media.src = objectURL || source;
      } catch (_) { if (status) status.textContent = "Предпросмотр файла недоступен."; }
    } };
  }
  function bindVideoEffects(panel, document) {
    let expanded = null;
    const expand = edit => {
      expanded?.setAttribute("aria-expanded", "false");
      expanded = edit;
      expanded?.setAttribute("aria-expanded", "true");
    };
    for (const section of panel.querySelectorAll(".video-enhancement")) {
      const label = section.querySelector(":scope > .video-enhancement-toggle");
      const fields = section.querySelector(":scope > .video-enhancement-settings");
      const toggle = label?.querySelector('input[type="checkbox"]');
      if (!toggle) continue;
      section.classList.add("video-effect", "effect-row");
      label.classList.add("effect-switch");
      const badge = label.querySelector(":scope > b");
      if (badge) label.after(badge);
      if (!fields) continue;

      // Keep the original label for search, profile summaries and the off state.
      const edit = document.createElement("button");
      edit.type = "button";
      edit.className = "effect-edit";
      edit.textContent = label.querySelector("strong").textContent;
      toggle.setAttribute("aria-label", edit.textContent);
      fields.id ||= "video-fields-" + toggle.name;
      edit.setAttribute("aria-controls", fields.id);
      edit.setAttribute("aria-expanded", "false");
      label.after(edit);
      const hints = label.querySelectorAll("small, .workflow-load-note");
      if (hints.length) fields.prepend(...hints);
      toggle.addEventListener("change", () => {
        if (toggle.checked) expand(edit);
        else if (expanded === edit) expand(null);
      });
      edit.addEventListener("click", () => {
        expand(expanded === edit ? null : edit);
        edit.scrollIntoView({ block: "nearest" });
      });
      const reveal = () => { if (toggle.checked) expand(edit); };
      section.addEventListener("studio-reveal", reveal);
      fields.addEventListener("invalid", reveal, true);
    }
  }
  function bindUI({ root, window, document }) {
    const workspace = root.querySelector(".studio-workspace");
    const tabs = [...root.querySelectorAll("[data-studio-tab]")];
    const settings = root.querySelector("#studio-settings");
    const result = root.querySelector("#generation-result");
    const empty = root.querySelector("#studio-result-empty");
    const historyResult = root.querySelector("#generation-recent-inspector");
    const narrow = window.matchMedia("(max-width: 899px)");
    const settingsTabs = [...root.querySelectorAll("[data-studio-settings-tab]")];
    const settingsPanels = [...root.querySelectorAll("[data-studio-settings-panel]")];
    const panelByTab = new Map(settingsPanels.map(panel => [panel.dataset.studioSettingsPanel, panel]));
    if (panelByTab.has("processing")) bindVideoEffects(panelByTab.get("processing"), document);
    const settingsBody = settings?.querySelector(".studio-settings-body");
    const settingsOpeners = ["#studio-settings-open", "#studio-settings-mobile-open"].map(selector => root.querySelector(selector));
    const shortcuts = {
      audio: root.querySelector("[data-aihub-open-audio]"),
      series: root.querySelector("[data-aihub-open-carousel]"),
      processing: root.querySelector("[data-video-open-processing]"),
    };
    let activeSettings = "size";
    let settingsShortcut = null;
    const visibleSettingsOpener = () => settingsOpeners[narrow.matches ? 1 : 0];
    const picker = root.querySelector("#studio-workflow-dialog");
    const pickerTrigger = root.querySelector("#studio-workflow-open");
    const pickerLabel = root.querySelector("#studio-workflow-current");
    const aspect = root.querySelector("#generation-aspect");
    const workflowChoices = () => [...root.querySelectorAll(".generation-workflow-choice")];
    const syncWorkflowPicker = () => {
      const choices = workflowChoices();
      const selected = choices.find(choice => !choice.hidden && choice.classList.contains("is-selected"));
      const label = selected?.querySelector("strong")?.textContent?.trim() || "Выберите схему";
      if (pickerLabel && pickerLabel.textContent !== label) pickerLabel.textContent = label;
      if (pickerTrigger) pickerTrigger.disabled = !choices.some(choice => !choice.hidden);
      const model = root.querySelector("#generation-model");
      if (!model) return;
      [...model.options].filter(option => option.value).forEach(option => {
        if (option.textContent !== option.dataset.compactLabel) option.dataset.fullLabel = option.textContent.trim();
        const compact = compactModelLabel(option.dataset.fullLabel);
        if (option.textContent !== compact) option.textContent = compact;
        option.dataset.compactLabel = compact;
        option.title = option.dataset.fullLabel;
      });
      model.title = model.selectedOptions[0]?.dataset.fullLabel || "";
    };
    const openWorkflowPicker = () => {
      if (!picker || !pickerTrigger || picker.open || pickerTrigger.disabled) return;
      syncWorkflowPicker();
      picker.showModal();
      document.body.classList.add("studio-picker-open");
      pickerTrigger.setAttribute("aria-expanded", "true");
      const choices = workflowChoices().filter(choice => !choice.hidden && !choice.disabled);
      (choices.find(choice => choice.classList.contains("is-selected")) || choices[0])?.focus({ preventScroll: true });
    };
    pickerTrigger?.addEventListener("click", openWorkflowPicker);
    root.querySelector("#studio-workflow-close")?.addEventListener("click", () => picker.close());
    picker?.addEventListener("close", () => {
      document.body.classList.remove("studio-picker-open");
      pickerTrigger?.setAttribute("aria-expanded", "false");
      pickerTrigger?.focus({ preventScroll: true });
    });
    picker?.addEventListener("click", event => {
      const choice = event.target.closest(".generation-workflow-choice");
      if (choice && !choice.disabled) { picker.close(); return; }
      if (event.target !== picker) return;
      const bounds = picker.getBoundingClientRect();
      if (event.clientX < bounds.left || event.clientX > bounds.right || event.clientY < bounds.top || event.clientY > bounds.bottom) picker.close();
    });
    picker?.addEventListener("keydown", event => {
      if (!event.target.closest(".generation-workflow-choice") || !["ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) return;
      const choices = workflowChoices().filter(choice => !choice.hidden && !choice.disabled);
      if (!choices.length) return;
      event.preventDefault();
      const index = choices.indexOf(document.activeElement);
      const next = event.key === "Home" ? 0 : event.key === "End" ? choices.length - 1
        : (index + (event.key === "ArrowDown" ? 1 : -1) + choices.length) % choices.length;
      choices[next].focus();
    });
    window.addEventListener("pagehide", () => { if (picker?.open) picker.close(); });
    const selectSettings = (id, { focus = false } = {}) => {
      const available = settingsTabs.filter(tab => !tab.hidden);
      const next = available.find(tab => tab.dataset.studioSettingsTab === id) || available[0];
      if (!next) return;
      const changed = activeSettings !== next.dataset.studioSettingsTab;
      activeSettings = next.dataset.studioSettingsTab;
      settingsTabs.forEach(tab => {
        tab.setAttribute("aria-selected", String(tab === next));
        tab.tabIndex = tab === next ? 0 : -1;
      });
      settingsPanels.forEach(panel => { panel.hidden = panel.dataset.studioSettingsPanel !== activeSettings; });
      if (changed && settingsBody) settingsBody.scrollTop = 0;
      if (focus) next.focus({ preventScroll: true });
    };
    const hasSettings = container => [...container.children].some(child => !child.hidden && !child.inert &&
      (!child.matches(".studio-basic-settings, .studio-option-fields") || hasSettings(child)));
    const syncOptions = () => {
      const focusedTab = settingsTabs.find(tab => tab === document.activeElement);
      const video = root.querySelector("#template-id")?.value === "minimax-h3-video";
      settings?.toggleAttribute("data-video-settings", video);
      settings?.querySelectorAll("[data-video-tab-label]").forEach(label => {
        label.dataset.standardTabLabel ||= label.textContent;
        label.textContent = video ? label.dataset.videoTabLabel : label.dataset.standardTabLabel;
      });
      settings?.querySelectorAll("[data-studio-settings-more]").forEach(details => {
        details.hidden = ![...details.children].some(child => child.tagName !== "SUMMARY" && !child.hidden && !child.inert);
      });
      settingsTabs.forEach(tab => { tab.hidden = !hasSettings(panelByTab.get(tab.dataset.studioSettingsTab)); });
      if (shortcuts.processing) {
        shortcuts.processing.hidden = !video || !settingsTabs.some(tab => tab.dataset.studioSettingsTab === "processing" && !tab.hidden);
      }
      selectSettings(activeSettings, { focus: Boolean(focusedTab?.hidden) });
    };
    const show = (view, { focus = false } = {}) => {
      if (!workspace) return;
      workspace.dataset.studioView = view === "result" ? "result" : "configure";
      if (narrow.matches && view === "result" && settings?.open) settings.close();
      tabs.forEach((tab) => {
        const selected = tab.dataset.studioTab === workspace.dataset.studioView;
        tab.classList.toggle("is-active", selected);
        tab.setAttribute("aria-selected", String(selected));
        tab.tabIndex = selected ? 0 : -1;
        if (focus && selected) tab.focus({ preventScroll: true });
      });
    };
    tabs.forEach((tab, index) => {
      tab.addEventListener("click", () => show(tab.dataset.studioTab));
      tab.addEventListener("keydown", (event) => {
        if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
        event.preventDefault();
        const next = event.key === "Home" ? 0 : event.key === "End" ? tabs.length - 1 : (index + 1) % tabs.length;
        show(tabs[next].dataset.studioTab, { focus: true });
      });
    });
    const setSettingsExpanded = expanded => settingsOpeners.forEach(button => button?.setAttribute("aria-expanded", String(expanded)));
    const openSettings = (tabID = activeSettings, { focus = true } = {}) => {
      if (!settings) return;
      show("configure");
      syncOptions();
      selectSettings(tabID);
      if (!settings.open) {
        if (narrow.matches) settings.showModal();
        else settings.show();
        setSettingsExpanded(true);
      }
      selectSettings(activeSettings, { focus });
      if (focus && !narrow.matches) settings.scrollIntoView({ block: "start", behavior: "instant" });
    };
    settingsOpeners.forEach(button => button?.addEventListener("click", () => { settingsShortcut = null; openSettings(); }));
    const dockSettings = root.querySelector("[data-dock-settings]");
    dockSettings?.addEventListener("click", () => {
      settingsShortcut = dockSettings;
      openSettings("processing");
    });
    for (const [tab, shortcut] of Object.entries(shortcuts)) {
      shortcut?.addEventListener("click", () => { settingsShortcut = shortcut; openSettings(tab); });
    }
    ["#studio-settings-close", "#studio-settings-done"].forEach(selector => root.querySelector(selector)?.addEventListener("click", () => settings.close()));
    settingsTabs.forEach(tab => tab.addEventListener("click", () => selectSettings(tab.dataset.studioSettingsTab)));
    settings?.addEventListener("close", () => {
      if (settings.open) return;
      setSettingsExpanded(false);
      const opener = settingsShortcut?.getClientRects().length ? settingsShortcut : visibleSettingsOpener();
      settingsShortcut = null;
      if (!narrow.matches || workspace?.dataset.studioView !== "result") opener?.focus({ preventScroll: true });
    });
    settings?.addEventListener("keydown", event => {
      if (event.key === "Escape" && !narrow.matches) { event.preventDefault(); settings.close(); return; }
      const current = event.target.closest("[data-studio-settings-tab]");
      if (!current || !["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
      const available = settingsTabs.filter(tab => !tab.hidden);
      const index = available.indexOf(current);
      const next = event.key === "Home" ? 0 : event.key === "End" ? available.length - 1
        : (index + (event.key === "ArrowRight" ? 1 : -1) + available.length) % available.length;
      event.preventDefault();
      selectSettings(available[next].dataset.studioSettingsTab, { focus: true });
    });
    settings?.addEventListener("click", (event) => {
      if (!narrow.matches || event.target !== settings) return;
      const r = settings.getBoundingClientRect();
      if (event.clientX < r.left || event.clientX > r.right || event.clientY < r.top || event.clientY > r.bottom) settings.close();
    });
    narrow.addEventListener("change", () => {
      if (!settings?.open) return;
      settings.close();
      openSettings(activeSettings);
    });
    aspect?.addEventListener("change", () => {
      if (aspect.value === "custom") openSettings("size");
    });
    const syncResult = () => { if (empty && result) empty.hidden = !result.hidden || Boolean(historyResult && !historyResult.hidden); };
    if (result) new window.MutationObserver(syncResult).observe(result, { attributes: true, attributeFilter: ["hidden"] });
    if (historyResult) new window.MutationObserver(syncResult).observe(historyResult, { attributes: true, attributeFilter: ["hidden"] });
    syncResult();
    const editor = root.querySelector(".studio-editor");
    const dock = root.querySelector(".generation-run-dock");
    const mobileNav = document.querySelector(".workspace-mobile-nav");
    const syncDock = () => {
      if (!editor || !dock || !narrow.matches || !editor.getClientRects().length) return;
      const bounds = editor.getBoundingClientRect();
      const navHeight = mobileNav?.getBoundingClientRect().height || 0;
      root.style.setProperty("--studio-dock-bottom", `${navHeight}px`);
      root.style.setProperty("--studio-dock-left", `${bounds.left}px`);
      root.style.setProperty("--studio-dock-width", `${bounds.width}px`);
      root.style.setProperty("--studio-dock-height", `${dock.getBoundingClientRect().height}px`);
      root.classList.add("studio-dock-ready");
    };
    if (editor && dock && window.ResizeObserver) {
      const dockObserver = new window.ResizeObserver(syncDock);
      [editor, dock, mobileNav].filter(Boolean).forEach(element => dockObserver.observe(element));
      window.addEventListener("resize", syncDock);
      syncDock();
    }
    let restingHeight = window.innerHeight;
    let keyboardFrame;
    const syncKeyboard = () => {
      const viewport = window.visualViewport;
      const field = document.activeElement;
      const typing = narrow.matches && root.contains(field) &&
        field.matches('textarea, input:is([type="text"], [type="search"], [type="number"], [type="url"], [type="email"], :not([type]))');
      if (!typing) restingHeight = window.innerHeight;
      // Some mobile browsers resize both viewports when the keyboard opens.
      const height = viewport?.height ?? window.innerHeight;
      const compact = typing && (height < 540 || Math.max(restingHeight, window.innerHeight) - height > 120);
      root.classList.toggle("studio-keyboard-open", compact);
      window.cancelAnimationFrame(keyboardFrame);
      if (!compact || field.closest("dialog")) return;
      keyboardFrame = window.requestAnimationFrame(() => {
        const bounds = field.getBoundingClientRect();
        const top = viewport?.offsetTop ?? 0;
        const available = height - 88;
        if (document.activeElement !== field || bounds.height > available) return;
        if (bounds.top < top + 68 || bounds.bottom > top + height - 12) {
          window.scrollBy({ top: bounds.top - top - 68 - (available - bounds.height) / 2, behavior: "instant" });
        }
      });
    };
    window.addEventListener("resize", syncKeyboard);
    window.visualViewport?.addEventListener("resize", syncKeyboard);
    document.addEventListener("focusin", syncKeyboard);
    document.addEventListener("focusout", syncKeyboard);
    const revealField = field => {
      show("configure");
      const panel = field?.closest("[data-studio-settings-panel]");
      if (panel) openSettings(panel.dataset.studioSettingsPanel, { focus: false });
      field?.dispatchEvent(new CustomEvent("studio-reveal", { bubbles: true }));
      for (let parent = field?.parentElement; parent && parent !== root; parent = parent.parentElement) {
        if (parent.tagName === "DETAILS") parent.open = true;
      }
      field?.scrollIntoView({ block: "center", behavior: "instant" });
      field?.focus({ preventScroll: true });
    };
    document.addEventListener("workspace-find-settings", ({ detail: add }) => {
      for (const tab of settingsTabs.filter(tab => !tab.hidden)) {
        const id = tab.dataset.studioSettingsTab;
        add("Настройки", tab.textContent, () => openSettings(id));
      }
      for (const tab of settingsTabs.filter(tab => !tab.hidden)) {
        const panel = panelByTab.get(tab.dataset.studioSettingsTab);
        for (const label of panel.querySelectorAll("label")) {
          const field = label.control;
          if (!field || field.disabled || label.closest("[inert], [hidden]:not([data-studio-settings-panel]), [data-krea-pro-controls]")) continue;
          const title = label.querySelector(".ui-field-label, strong, span");
          if (title) add(tab.textContent, title.textContent, () => revealField(field), field.name);
        }
      }
    });
    return { show, openSettings, syncOptions, syncWorkflowPicker, revealField,
      placePrompt(afterSources) {
        const prompt = root.querySelector("#studio-editor > .generation-prompt-fields");
        const next = root.querySelector(afterSources ? ".studio-quick-settings" : ".studio-models");
        if (prompt && next && prompt.nextElementSibling !== next) next.before(prompt);
      },
    };
  }
  const api = { activeImageLimit, chooseModel, settingChanges, compactModelLabel, fragmentBounds, bindReferencePlayer, bindUI };
  if (typeof module === "object" && module.exports) module.exports = api;
  host.AIGatewayGeneration = host.AIGatewayGeneration || {};
  host.AIGatewayGeneration.studio = api;
})(typeof window !== "undefined" ? window : globalThis);
