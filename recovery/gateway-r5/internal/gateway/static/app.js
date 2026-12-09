(() => {
  if (window.location.pathname === "/app") {
    const url = new URL(window.location.href);
    if (url.searchParams.has("mining")) {
      url.searchParams.delete("mining");
      window.history.replaceState(window.history.state, "", url);
    }
  }

  const accountExpiryNodes = [...document.querySelectorAll("[data-account-expiry]")];
  if (accountExpiryNodes.length) {
    const formatAccountExpiry = (deadline) => {
      const secondsLeft = Math.ceil((deadline - Date.now()) / 1000);
      if (!Number.isFinite(secondsLeft) || secondsLeft <= 0) return "Срок истёк · ожидает удаления";
      const days = Math.floor(secondsLeft / 86400);
      const hours = Math.floor((secondsLeft % 86400) / 3600);
      const minutes = Math.floor((secondsLeft % 3600) / 60);
      const seconds = secondsLeft % 60;
      if (days > 0) return `Удаление через ${days} д. ${hours} ч.`;
      if (hours > 0) return `Удаление через ${hours} ч. ${minutes} мин.`;
      if (minutes > 0) return `Удаление через ${minutes} мин. ${seconds} сек.`;
      return `Удаление через ${seconds} сек.`;
    };
    const refreshAccountExpiry = () => {
      accountExpiryNodes.forEach((node) => {
        const deadline = Number(node.dataset.accountExpiry);
        const expired = Number.isFinite(deadline) && deadline <= Date.now();
        node.textContent = formatAccountExpiry(deadline);
        node.classList.toggle("is-expired", expired);
      });
    };
    refreshAccountExpiry();
    window.setInterval(refreshAccountExpiry, 1000);
  }


  document.querySelectorAll('input[type="password"]').forEach((input) => {
    if (input.closest("[data-auth-form], [data-account-password-form]")) return;
    const wrapper = document.createElement("span");
    wrapper.className = "password-field";
    input.parentNode.insertBefore(wrapper, input);
    wrapper.appendChild(input);
    const toggle = document.createElement("button");
    toggle.type = "button";
    toggle.className = "password-toggle";
    toggle.textContent = "Показать";
    toggle.setAttribute("aria-label", "Показать пароль");
    toggle.addEventListener("click", () => {
      const visible = input.type === "text";
      input.type = visible ? "password" : "text";
      toggle.textContent = visible ? "Показать" : "Скрыть";
      toggle.setAttribute("aria-label", visible ? "Показать пароль" : "Скрыть пароль");
    });
    wrapper.appendChild(toggle);
  });

  document.querySelectorAll("form[data-quick-generation-priority]").forEach((form) => {
    const toggle = form.querySelector('input[name="enabled"]');
    if (!toggle) return;
    let saving = false;
    toggle.addEventListener("change", async () => {
      if (saving) return;
      const previous = !toggle.checked;
      const body = new URLSearchParams(new FormData(form));
      body.set("enabled", toggle.checked ? "on" : "");
      saving = true;
      toggle.disabled = true;
      form.classList.add("is-saving");
      try {
        const response = await fetch(form.action, {
          method: "POST",
          headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded;charset=UTF-8" },
          body,
          credentials: "same-origin",
        });
        const payload = await response.json().catch(() => ({}));
        if (!response.ok || typeof payload.enabled !== "boolean") throw new Error(payload.error || "Не удалось сохранить приоритет");
        toggle.checked = payload.enabled;
        form.title = payload.enabled
          ? "Повышенный приоритет новых заданий. Уже выполняющаяся работа не прерывается."
          : "Обычный приоритет новых заданий.";
      } catch (_) {
        toggle.checked = previous;
        form.title = "Не удалось сохранить настройку. Проверьте соединение и повторите попытку.";
      } finally {
        toggle.disabled = false;
        form.classList.remove("is-saving");
        saving = false;
      }
    });
  });

  const sensitiveContentStorageKey = "ai-gateway.show-sensitive-content";
  const sensitiveToggles = [...document.querySelectorAll("[data-sensitive-toggle]")];
  const applySensitiveContentPreference = (enabled) => {
    document.body.classList.toggle("show-sensitive-content", enabled);
    sensitiveToggles.forEach((toggle) => { toggle.checked = enabled; });
    try { window.localStorage.setItem(sensitiveContentStorageKey, enabled ? "true" : "false"); } catch (_) {}
  };
  let showSensitiveContent = false;
  try { showSensitiveContent = window.localStorage.getItem(sensitiveContentStorageKey) === "true"; } catch (_) {}
  applySensitiveContentPreference(showSensitiveContent);
  sensitiveToggles.forEach((toggle) => toggle.addEventListener("change", () => applySensitiveContentPreference(toggle.checked)));
  const revealSensitiveMedia = (trigger) => {
    const media = trigger?.closest?.(".sensitive-media");
    if (!media || document.body.classList.contains("show-sensitive-content") || media.classList.contains("is-revealed")) return false;
    media.classList.add("is-revealed");
    trigger.setAttribute("aria-label", "Контент показан. Нажмите, чтобы открыть результат");
    return true;
  };
  window.aiGatewaySensitiveContent = { reveal: revealSensitiveMedia };


  document.querySelectorAll("table").forEach((table) => {
    const labels = [...table.querySelectorAll("thead th")].map((cell) => cell.textContent.trim());
    table.querySelectorAll("tbody tr").forEach((row) => {
      [...row.children].forEach((cell, index) => {
        if (labels[index]) cell.dataset.label = labels[index];
      });
    });
  });

  const systemMonitoring = document.querySelector("[data-system-monitoring]");
  if (systemMonitoring) {
    const percent = (value) => Math.max(0, Math.min(100, Number(value) || 0));
    const bytes = (value) => {
      const size = Number(value) || 0;
      const units = ["Б", "КБ", "МБ", "ГБ", "ТБ"];
      let index = 0;
      let displayed = size;
      while (displayed >= 1024 && index < units.length - 1) {
        displayed /= 1024;
        index += 1;
      }
      return `${displayed.toFixed(1)} ${units[index]}`;
    };
    const setGauge = (name, value, main, detail, total = "") => {
      const gauge = systemMonitoring.querySelector(`[data-gauge="${name}"]`);
      if (gauge) {
        gauge.hidden = value === null;
        gauge.style.setProperty("--value", String(percent(value)));
      }
      const readout = systemMonitoring.querySelector(`[data-gauge-value="${name}"]`);
      if (readout) {
        readout.textContent = main;
        if (total) {
          const capacity = document.createElement("small");
          capacity.textContent = `из ${total}`;
          readout.append(" ", capacity);
        }
      }
      const status = systemMonitoring.querySelector(`[data-gauge-detail="${name}"]`);
      if (status) status.textContent = detail;
    };
    const renderOnlineUsers = (users) => {
      const target = systemMonitoring.querySelector("[data-online-users]");
      systemMonitoring.querySelectorAll("[data-online-count]").forEach((node) => {
        const limit = Number(node.dataset.onlineCountLimit);
        node.textContent = (limit > 0 && users.length >= limit ? "≥" : "") + String(users.length);
      });
      if (!target) return;
      target.replaceChildren();
      if (!users.length) {
        const empty = document.createElement("p");
        empty.className = "muted";
        empty.textContent = "Нет активных сессий за последние 5 минут.";
        target.append(empty);
        return;
      }
      users.forEach((user) => {
        const item = document.createElement("div");
        item.className = "online-user";
        const dot = document.createElement("i");
        const copy = document.createElement("div");
        const name = document.createElement("strong");
        name.textContent = user.username;
        const detail = document.createElement("small");
        const role = user.role === "admin" ? "администратор" : "пользователь";
        const seen = user.last_seen_at ? new Date(user.last_seen_at).toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" }) : "только что";
        detail.textContent = `${role} · активен ${seen}`;
        copy.append(name, detail);
        item.append(dot, copy);
        target.append(item);
      });
    };
    const historySeries = [
      { key: "cpu", label: "ЦП", color: "var(--color-chart-cpu)", value: (metric) => metric.cpu_percent },
      { key: "memory", label: "ОЗУ", color: "var(--color-chart-memory)", value: (metric) => metric.memory_total_bytes > 0 ? metric.memory_used_bytes * 100 / metric.memory_total_bytes : null },
      { key: "gpu", label: "GPU", color: "var(--color-chart-gpu)", value: (metric) => metric.gpu_available ? metric.gpu_percent : null },
      { key: "gpu-memory", label: "VRAM", color: "var(--color-chart-vram)", value: (metric) => metric.gpu_available && metric.gpu_memory_total_bytes > 0 ? metric.gpu_memory_used_bytes * 100 / metric.gpu_memory_total_bytes : null },
    ];
    const activeHistorySeries = new Set(historySeries.map(({ key }) => key));
    const initialHistory = [...systemMonitoring.querySelectorAll("[data-history-point]")].map((node) => ({
      recorded_at: node.dataset.recordedAt,
      cpu_percent: Number(node.dataset.cpu),
      memory_used_bytes: Number(node.dataset.memoryUsed),
      memory_total_bytes: Number(node.dataset.memoryTotal),
      gpu_available: node.dataset.gpuAvailable === "true",
      gpu_percent: Number(node.dataset.gpu),
      gpu_memory_used_bytes: Number(node.dataset.gpuMemoryUsed),
      gpu_memory_total_bytes: Number(node.dataset.gpuMemoryTotal),
    }));
    const initialMarkers = [...systemMonitoring.querySelectorAll("[data-generation-marker]")].map((node) => ({
      created_at: node.dataset.createdAt,
      public_id: node.dataset.publicId,
      state: node.dataset.state,
      model_name: node.dataset.model,
      workflow_id: node.dataset.workflow,
    }));
    const historyWindows = new Set([15, 60, 360, 1440]);
    let historyWindow = 1440;
    const chartHeight = 248;
    const chartInset = { top: 14, right: 18, bottom: 30, left: 42 };
    const maxSampleGap = 90_000; // The Windows sampler normally runs every 30 seconds.
    const svgNode = (name, attributes = {}) => {
      const node = document.createElementNS("http://www.w3.org/2000/svg", name);
      Object.entries(attributes).forEach(([key, value]) => node.setAttribute(key, String(value)));
      return node;
    };
    const historyValue = (metric, series) => {
      const raw = series.value(metric);
      return raw === null || raw === undefined ? null : percent(raw);
    };
    const historyTime = (value) => new Date(value).toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" });
    const historyDateTime = (value) => new Date(value).toLocaleString("ru-RU", { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit" });
    const renderHistory = (allHistory) => {
      const chart = systemMonitoring.querySelector("[data-system-history]");
      const caption = systemMonitoring.querySelector("[data-system-history-caption]");
      const summary = systemMonitoring.querySelector("[data-system-history-summary]");
      if (!chart) return;
      const snapshotTime = Date.parse(systemMonitoring.querySelector("[data-ops-snapshot-time]")?.dateTime);
      const lastSampleTime = Date.parse(allHistory[allHistory.length - 1]?.recorded_at);
      const lastTimestamp = Math.max(Number.isFinite(snapshotTime) ? snapshotTime : Date.now(), Number.isFinite(lastSampleTime) ? lastSampleTime : 0);
      const timeSpan = historyWindow * 60_000;
      const firstTimestamp = lastTimestamp - timeSpan;
      const insideWindow = value => {
        const timestamp = Date.parse(value);
        return timestamp >= firstTimestamp && timestamp <= lastTimestamp;
      };
      const history = allHistory.filter(metric => insideWindow(metric.recorded_at));
      const markers = systemMonitoring._markers || [];
      const visibleMarkers = markers.filter(marker => insideWindow(marker.created_at));
      chart.replaceChildren();
      if (summary) summary.replaceChildren();
      if (caption) caption.textContent = `Замеров: ${history.length} · заданий: ${visibleMarkers.length}`;
      if (history.length < 2) {
        const empty = document.createElement("p");
        empty.className = "muted";
        empty.textContent = history.length ? "За этот период есть только один замер." : "За этот период нет замеров.";
        chart.append(empty);
        return;
      }
      const chartWidth = Math.max(240, chart.clientWidth);
      const plotWidth = chartWidth - chartInset.left - chartInset.right;
      const plotHeight = chartHeight - chartInset.top - chartInset.bottom;
      const xFor = (timestamp) => chartInset.left + Math.max(0, Math.min(1, (timestamp - firstTimestamp) / timeSpan)) * plotWidth;
      const timestamps = history.map(metric => Date.parse(metric.recorded_at));
      const yFor = (value) => chartInset.top + (100 - value) * plotHeight / 100;
      const svg = svgNode("svg", { viewBox: `0 0 ${chartWidth} ${chartHeight}`, preserveAspectRatio: "none", role: "img", "aria-label": "Линейный график нагрузки сервера" });
      const grid = svgNode("g", { class: "system-history-grid" });
      [0, 25, 50, 75, 100].forEach((value) => {
        const y = yFor(value);
        grid.append(svgNode("line", { x1: chartInset.left, x2: chartWidth - chartInset.right, y1: y, y2: y }));
        const label = svgNode("text", { x: chartInset.left - 9, y: y + 4, "text-anchor": "end" });
        label.textContent = `${value}%`;
        grid.append(label);
      });
      const firstTime = svgNode("text", { class: "system-history-time", x: chartInset.left, y: chartHeight - 8, "text-anchor": "start" });
      firstTime.textContent = historyTime(firstTimestamp);
      const lastTime = svgNode("text", { class: "system-history-time", x: chartWidth - chartInset.right, y: chartHeight - 8, "text-anchor": "end" });
      lastTime.textContent = historyTime(lastTimestamp);
      grid.append(firstTime, lastTime);
      svg.append(grid);
      const lines = svgNode("g", { class: "system-history-lines" });
      historySeries.filter(({ key }) => activeHistorySeries.has(key)).forEach((series) => {
        let segment = [];
        const appendSegment = () => {
          if (segment.length > 1) lines.append(svgNode("polyline", { points: segment.map(([x, y]) => `${x},${y}`).join(" "), stroke: series.color }));
          if (segment.length === 1) lines.append(svgNode("circle", { cx: segment[0][0], cy: segment[0][1], r: 2, fill: series.color }));
          segment = [];
        };
        history.forEach((metric, index) => {
          const value = historyValue(metric, series);
          if (index > 0 && timestamps[index] - timestamps[index - 1] > maxSampleGap) appendSegment();
          if (value === null) {
            appendSegment();
            return;
          }
          segment.push([xFor(timestamps[index]).toFixed(2), yFor(value).toFixed(2)]);
        });
        appendSegment();
      });
      svg.append(lines);
      const markerGroup = svgNode("g", { class: "system-history-markers", role: "group", "aria-label": "Создание заданий генерации" });
      visibleMarkers.forEach((marker) => {
        const x = xFor(Date.parse(marker.created_at));
        const line = svgNode("line", {
          class: `is-${marker.state || "unknown"}`,
          x1: x, x2: x,
          y1: chartHeight - chartInset.bottom - 13, y2: chartHeight - chartInset.bottom,
        });
        const title = svgNode("title");
        title.textContent = `${historyDateTime(marker.created_at)} · ${marker.model_name || marker.workflow_id || "Генерация"}`;
        line.append(title);
        markerGroup.append(line);
      });
      svg.append(markerGroup);
      const cursor = svgNode("g", { class: "system-history-cursor", hidden: "hidden" });
      const cursorLine = svgNode("line", { x1: 0, x2: 0, y1: chartInset.top, y2: chartHeight - chartInset.bottom });
      cursor.append(cursorLine);
      svg.append(cursor);
      const interaction = svgNode("rect", { class: "system-history-hit", x: chartInset.left, y: chartInset.top, width: plotWidth, height: plotHeight });
      svg.append(interaction);
      const tooltip = document.createElement("div");
      tooltip.className = "system-history-tooltip";
      tooltip.hidden = true;
      const showPoint = (event) => {
        const bounds = svg.getBoundingClientRect();
        const relative = Math.max(chartInset.left / chartWidth, Math.min(1 - chartInset.right / chartWidth, (event.clientX - bounds.left) / bounds.width));
        const targetTimestamp = firstTimestamp + ((relative * chartWidth - chartInset.left) / plotWidth) * timeSpan;
        let index = 0;
        let end = timestamps.length - 1;
        while (index < end) {
          const middle = Math.floor((index + end) / 2);
          if (timestamps[middle] < targetTimestamp) index = middle + 1; else end = middle;
        }
        if (index > 0 && targetTimestamp - timestamps[index - 1] < timestamps[index] - targetTimestamp) index--;
        const metric = history[index];
        const x = xFor(timestamps[index]);
        cursor.removeAttribute("hidden");
        cursorLine.setAttribute("x1", x);
        cursorLine.setAttribute("x2", x);
        tooltip.replaceChildren();
        const title = document.createElement("strong");
        title.textContent = historyDateTime(metric.recorded_at);
        tooltip.append(title);
        historySeries.filter(({ key }) => activeHistorySeries.has(key)).forEach((series) => {
          const value = historyValue(metric, series);
          if (value === null) return;
          const row = document.createElement("span");
          row.innerHTML = `<i style="--series-color:${series.color}"></i>${series.label}<b>${Math.round(value)}%</b>`;
          tooltip.append(row);
        });
        const nearbyMarkers = visibleMarkers.filter((marker) => Math.abs(Date.parse(marker.created_at) - timestamps[index]) <= maxSampleGap);
        if (nearbyMarkers.length) {
          const row = document.createElement("span");
          row.innerHTML = `<i style="--series-color:var(--color-chart-memory)"></i>Новые задания<b>${nearbyMarkers.length}</b>`;
          tooltip.append(row);
        }
        tooltip.hidden = false;
        tooltip.style.left = `${Math.max(8, Math.min(chart.clientWidth - tooltip.offsetWidth - 8, (x / chartWidth) * chart.clientWidth + 12))}px`;
        tooltip.style.top = "18px";
      };
      interaction.addEventListener("pointermove", showPoint);
      interaction.addEventListener("pointerenter", showPoint);
      interaction.addEventListener("pointerdown", showPoint);
      interaction.addEventListener("pointerleave", () => { cursor.setAttribute("hidden", "hidden"); tooltip.hidden = true; });
      chart.append(svg, tooltip);
      if (summary) {
        historySeries.forEach((series) => {
          const values = history.map((metric) => historyValue(metric, series)).filter((value) => value !== null);
          if (!values.length) return;
          const item = document.createElement("div");
          item.style.setProperty("--series-color", series.color);
          const label = document.createElement("span");
          label.innerHTML = "<i></i>";
          label.append(series.label);
          const current = document.createElement("strong");
          current.textContent = `${Math.round(values[values.length - 1])}% · последний`;
          const range = document.createElement("small");
          range.textContent = `мин. ${Math.round(Math.min(...values))}% · макс. ${Math.round(Math.max(...values))}%`;
          item.append(label, current, range);
          summary.append(item);
        });
      }
    };
    const windowButtons = systemMonitoring.querySelectorAll("[data-history-window]");
    windowButtons.forEach(button => button.addEventListener("click", () => {
      const minutes = Number(button.dataset.historyWindow);
      if (!historyWindows.has(minutes) || historyWindow === minutes) return;
      historyWindow = minutes;
      windowButtons.forEach(node => node.setAttribute("aria-pressed", String(node === button)));
      renderHistory(systemMonitoring._history || []);
    }));
    const chart = systemMonitoring.querySelector("[data-system-history]");
    if (chart && typeof ResizeObserver === "function") {
      let width = chart.clientWidth;
      const chartResize = new ResizeObserver(() => {
        if (width === chart.clientWidth) return;
        width = chart.clientWidth;
        if (width) renderHistory(systemMonitoring._history || []);
      });
      chartResize.observe(chart);
      systemMonitoring.addEventListener("operations:access-lost", () => chartResize.disconnect(), { once: true });
    }
    systemMonitoring.querySelectorAll("[data-history-series]").forEach((button) => {
      button.addEventListener("click", () => {
        const key = button.dataset.historySeries;
        if (!key) return;
        if (activeHistorySeries.has(key) && activeHistorySeries.size === 1) return;
        if (activeHistorySeries.has(key)) activeHistorySeries.delete(key); else activeHistorySeries.add(key);
        systemMonitoring.querySelectorAll("[data-history-series]").forEach((node) => {
          const active = activeHistorySeries.has(node.dataset.historySeries);
          node.classList.toggle("is-active", active);
          node.setAttribute("aria-pressed", String(active));
        });
        renderHistory(systemMonitoring._history || []);
      });
    });
    const dependencyStateClasses = ["online", "stale", "offline", "misconfigured"];
    const setDependencyState = (node, state) => {
      if (!node) return;
      dependencyStateClasses.forEach((name) => node.classList.toggle(name, name === state));
    };
    const dependencyTime = (value) => value ? new Date(value).toLocaleString("ru-RU", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" }) : "-";
    const workerStateClasses = ["waiting", "running", "healthy", "retrying", "stopped"];
    const setWorkerState = (node, state) => {
      if (!node) return;
      workerStateClasses.forEach((name) => node.classList.toggle(`is-${name}`, name === state));
    };
    const workerDuration = (milliseconds) => {
      const value = Number(milliseconds) || 0;
      if (value <= 0) return "-";
      if (value < 1000) return `${Math.round(value)} мс`;
      if (value < 60000) return `${(value / 1000).toFixed(value < 10000 ? 1 : 0)} сек.`;
      return `${Math.floor(value / 60000)} мин. ${Math.round(value % 60000 / 1000)} сек.`;
    };
    const refreshWorkerCountdowns = () => {
      systemMonitoring.querySelectorAll("[data-worker-next]").forEach((node) => {
        const deadline = Date.parse(node.dataset.nextRun || "");
        if (!Number.isFinite(deadline)) return;
        const seconds = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
        if (seconds <= 0) node.textContent = "сейчас";
        else if (seconds < 60) node.textContent = `через ${seconds} сек.`;
        else node.textContent = `через ${Math.ceil(seconds / 60)} мин.`;
      });
    };
    const renderWorkers = (workers) => {
      let running = 0;
      let retrying = 0;
      workers.forEach((worker) => {
        const row = systemMonitoring.querySelector(`[data-worker-key="${CSS.escape(worker.key)}"]`);
        if (!row) return;
        setWorkerState(row, worker.status);
        const status = row.querySelector("[data-worker-status]");
        if (status) {
          status.textContent = worker.status_label;
          setWorkerState(status, worker.status);
        }
        const success = row.querySelector("[data-worker-success]");
        if (success) success.textContent = dependencyTime(worker.last_success_at);
        const duration = row.querySelector("[data-worker-duration]");
        if (duration) duration.textContent = workerDuration(worker.last_duration_ms);
        const items = row.querySelector("[data-worker-items]");
        if (items) items.textContent = Number(worker.last_items || 0).toLocaleString("ru-RU");
        const next = row.querySelector("[data-worker-next]");
        if (next) {
          if (worker.next_run_at) next.dataset.nextRun = worker.next_run_at;
          else {
            delete next.dataset.nextRun;
            next.textContent = worker.running ? "после завершения" : "-";
          }
        }
        const error = row.querySelector("[data-worker-error]");
        if (error) {
          error.textContent = worker.last_error || "";
          error.hidden = !worker.last_error;
        }
        if (worker.status === "running") running += 1;
        if (worker.status === "retrying") retrying += 1;
      });
      const summary = systemMonitoring.querySelector("[data-worker-summary]");
      if (summary) {
        const details = [];
        if (running) details.push(`выполняется: ${running}`);
        if (retrying) details.push(`с ошибкой: ${retrying}`);
        summary.textContent = details.length ? `${workers.length} · ${details.join(" · ")}` : `${workers.length} процессов · без ошибок`;
      }
      refreshWorkerCountdowns();
    };
    const refreshDependencyCountdowns = () => {
      document.querySelectorAll("[data-dependency-next]").forEach((node) => {
        const deadline = Date.parse(node.dataset.nextCheck || "");
        if (!Number.isFinite(deadline)) {
          node.textContent = "после настройки";
          return;
        }
        const seconds = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
        node.textContent = seconds > 0 ? `через ${seconds} сек.` : "сейчас";
      });
    };
    const renderDependencies = (dependencies) => {
      dependencies.forEach((dependency) => {
        const row = systemMonitoring.querySelector(`[data-dependency-key="${CSS.escape(dependency.key)}"]`);
        if (row) {
          const stateNode = row.querySelector("[data-dependency-state]");
          if (stateNode) {
            stateNode.textContent = dependency.state_label;
            setDependencyState(stateNode, dependency.state);
          }
          const detail = row.querySelector("[data-dependency-detail]");
          if (detail) detail.textContent = dependency.detail || "Проверяем состояние.";
          const success = row.querySelector("[data-dependency-success]");
          if (success) success.textContent = dependencyTime(dependency.last_success_at);
          const data = row.querySelector("[data-dependency-data]");
          if (data) data.textContent = dependencyTime(dependency.last_data_at);
          const error = row.querySelector("[data-dependency-error]");
          if (error) {
            error.textContent = dependency.last_error || "";
            error.hidden = !dependency.last_error;
          }
          const next = row.querySelector("[data-dependency-next]");
          if (next) {
            if (dependency.next_check_at) next.dataset.nextCheck = dependency.next_check_at;
            else delete next.dataset.nextCheck;
          }
        }
        const summary = document.querySelector(`[data-dependency-summary="${CSS.escape(dependency.key)}"]`);
        if (summary) {
          setDependencyState(summary, dependency.state);
          const label = summary.querySelector("b");
          if (label) label.textContent = dependency.state_label;
        }
      });
      refreshDependencyCountdowns();
    };
    const renderSystem = (overview) => {
      const host = overview.host;
      const status = systemMonitoring.querySelector("[data-system-status]");
      const stateNode = systemMonitoring.querySelector("[data-agent-state]");
      const message = systemMonitoring.querySelector("[data-agent-message]");
      const lastData = systemMonitoring.querySelector("[data-system-last-data]");
      const database = systemMonitoring.querySelector("[data-database-size]");
      const agent = overview.agent || { state: overview.agent_available ? "online" : "offline", state_label: overview.agent_available ? "В сети" : "Нет связи", detail: overview.agent_message || "" };
      if (database) database.textContent = bytes(overview.database_bytes);
      if (status) {
        status.textContent = agent.state_label;
        setDependencyState(status, agent.state);
      }
      dependencyStateClasses.forEach((name) => systemMonitoring.classList.toggle(`is-${name}`, name === agent.state));
      if (stateNode) stateNode.textContent = agent.state_label;
      if (message) message.textContent = agent.detail || "Проверяем Windows-агент.";
      if (lastData) lastData.textContent = host?.recorded_at ? `Замер: ${dependencyTime(host.recorded_at)}` : "Нет замеров";
      const setCapacity = (name, present, used, total, label, missing) => {
        if (!present || !(total > 0)) return setGauge(name, null, "-", missing);
        setGauge(name, used * 100 / total, bytes(used), `${label} ${bytes(Math.max(0, total - used))}`, bytes(total));
      };
      setGauge("cpu", host?.cpu_percent ?? null, host ? `${Math.round(percent(host.cpu_percent))}%` : "-", host ? "Общая загрузка" : "Нет данных");
      setCapacity("memory", !!host, host?.memory_used_bytes, host?.memory_total_bytes, "Доступно", "Нет данных");
      const gpuAvailable = host?.gpu_available === true;
      setGauge("gpu", gpuAvailable ? host.gpu_percent : null, gpuAvailable ? `${Math.round(percent(host.gpu_percent))}%` : "-", gpuAvailable ? host.gpu_name || "Загрузка GPU" : "Нет данных GPU");
      setCapacity("gpu_memory", gpuAvailable, host?.gpu_memory_used_bytes, host?.gpu_memory_total_bytes, "Свободно", "Нет данных VRAM");
      renderOnlineUsers(overview.online_users || []);
      renderDependencies(overview.dependencies || []);
      renderWorkers(overview.workers || []);
      systemMonitoring._history = overview.history || [];
      systemMonitoring._markers = overview.generation_markers || [];
      renderHistory(systemMonitoring._history);
    };
    let systemPageActive = true;
    let systemAccessExpired = false;
    let systemReadSequence = 0;
    const refreshSystem = async () => {
      if (!systemPageActive || systemAccessExpired) return;
      const sequence = ++systemReadSequence;
      try {
        const response = await fetch("/admin/system/overview", { headers: { Accept: "application/json" }, cache: "no-store" });
        if (!systemPageActive || sequence !== systemReadSequence) return;
        if (response.redirected || response.status === 401 || response.status === 403) {
          systemAccessExpired = true; systemPoll.stop(); return;
        }
        if (!response.ok) return;
        const overview = await response.json();
        if (systemPageActive && sequence === systemReadSequence) renderSystem(overview);
      } catch (_) {
        // The last valid dashboard state remains visible while the host agent restarts.
      }
    };
    systemMonitoring._history = initialHistory;
    systemMonitoring._markers = initialMarkers;
    renderHistory(initialHistory);
    const systemPoll = window.AIGatewayLiveEvents.poll(refreshSystem, 10000, 60000);
    const operationsOwnsRefresh = systemMonitoring.hasAttribute("data-operations-page");
    if (operationsOwnsRefresh) {
      systemMonitoring.addEventListener("operations:snapshot", event => renderSystem(event.detail));
      systemMonitoring.addEventListener("operations:access-lost", () => { systemAccessExpired = true; });
    } else {
      refreshSystem();
      systemPoll.start();
    }
    window.addEventListener("pagehide", () => { systemPageActive = false; systemReadSequence++; systemPoll.stop(); });
    window.addEventListener("pageshow", () => {
      if (systemPageActive || systemAccessExpired) return;
      systemPageActive = true;
      if (!operationsOwnsRefresh) { refreshSystem(); systemPoll.start(); }
    });
    document.addEventListener("visibilitychange", () => {
      systemPoll.stop();
      if (!systemPageActive || systemAccessExpired || operationsOwnsRefresh) return;
      systemPoll.start(); if (!document.hidden) refreshSystem();
    });
    refreshDependencyCountdowns();
    window.setInterval(() => { if (systemPageActive && !systemAccessExpired && !document.hidden) refreshDependencyCountdowns(); }, 1000);
    refreshWorkerCountdowns();
    window.setInterval(() => { if (systemPageActive && !systemAccessExpired && !document.hidden) refreshWorkerCountdowns(); }, 1000);
  }


  const approvedSubmissions = new WeakSet();
  const confirmDialog = document.createElement("dialog");
  confirmDialog.className = "confirm-dialog ui-dialog";
  confirmDialog.setAttribute("aria-labelledby", "confirm-dialog-title");
  confirmDialog.setAttribute("aria-describedby", "confirm-dialog-message");

  const confirmBody = document.createElement("div");
  confirmBody.className = "confirm-dialog__body";
  const confirmMark = document.createElement("span");
  confirmMark.className = "confirm-dialog__mark";
  confirmMark.setAttribute("aria-hidden", "true");
  confirmMark.textContent = "!";
  const confirmCopy = document.createElement("div");
  const confirmTitle = document.createElement("h2");
  confirmTitle.id = "confirm-dialog-title";
  confirmTitle.textContent = "\u041f\u043e\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u0435 \u0434\u0435\u0439\u0441\u0442\u0432\u0438\u0435";
  const confirmMessage = document.createElement("p");
  confirmMessage.id = "confirm-dialog-message";
  confirmCopy.append(confirmTitle, confirmMessage);
  confirmBody.append(confirmMark, confirmCopy);

  const confirmActions = document.createElement("div");
  confirmActions.className = "confirm-dialog__actions";
  const cancelConfirm = document.createElement("button");
  cancelConfirm.type = "button";
  cancelConfirm.className = "ghost";
  cancelConfirm.textContent = "\u041e\u0442\u043c\u0435\u043d\u0430";
  const acceptConfirm = document.createElement("button");
  acceptConfirm.type = "button";
  acceptConfirm.className = "danger";
  acceptConfirm.textContent = "\u041f\u043e\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u044c";
  confirmActions.append(cancelConfirm, acceptConfirm);
  confirmDialog.append(confirmBody, confirmActions);
  document.body.appendChild(confirmDialog);
  const confirmationFocus = window.AIGatewayDialogFocus?.createFocusTrap?.({ root: confirmDialog });
  const updateConfirmationScrollFocus = () => {
    confirmBody.tabIndex = confirmBody.scrollHeight > confirmBody.clientHeight ? 0 : -1;
  };
  window.addEventListener("resize", () => {
    if (confirmDialog.open) updateConfirmationScrollFocus();
  });

  let pendingConfirmation = null;
  let confirmationTrigger = null;
  const closeConfirmation = () => {
    const trigger = confirmationTrigger;
    pendingConfirmation = null;
    confirmationTrigger = null;
    confirmationFocus?.deactivate({ restore: false });
    if (confirmDialog.open) confirmDialog.close();
    if (trigger?.isConnected) trigger.focus({ preventScroll: true });
  };
  const requestConfirmation = (trigger, message, callback) => {
    if (confirmDialog.open) return;
    pendingConfirmation = callback;
    confirmationTrigger = trigger;
    confirmMessage.textContent = message;
    confirmDialog.showModal();
    updateConfirmationScrollFocus();
    confirmationFocus?.activate({ trigger, initialFocus: cancelConfirm, onEscape: closeConfirmation });
    cancelConfirm.focus();
  };
  cancelConfirm.addEventListener("click", closeConfirmation);
  confirmDialog.addEventListener("cancel", (event) => {
    event.preventDefault();
    closeConfirmation();
  });
  acceptConfirm.addEventListener("click", () => {
    if (!confirmDialog.open) return;
    const callback = pendingConfirmation;
    closeConfirmation();
    callback?.();
  });
  confirmDialog.addEventListener("click", (event) => {
    if (event.target === confirmDialog) closeConfirmation();
  });
  confirmDialog.addEventListener("close", () => {
    // Native close events are queued and may arrive after the dialog reopens.
    if (!confirmDialog.open) closeConfirmation();
  });

  document.addEventListener("submit", (event) => {
    const form = event.target;
    const submitter = event.submitter;
    if (!(form instanceof HTMLFormElement) || !(submitter instanceof HTMLElement)) return;

    if (submitter.dataset.confirm && !approvedSubmissions.has(submitter)) {
      if (typeof confirmDialog.showModal !== "function") {
        if (!window.confirm(submitter.dataset.confirm)) {
          event.preventDefault();
          return;
        }
      } else {
        event.preventDefault();
        requestConfirmation(submitter, submitter.dataset.confirm, () => {
          if (!form.isConnected || !submitter.isConnected || submitter.form !== form || submitter.matches(":disabled")) return;
          approvedSubmissions.add(submitter);
          try {
            form.requestSubmit(submitter);
          } finally {
            // Invalid forms do not emit submit; approval belongs to this attempt only.
            approvedSubmissions.delete(submitter);
          }
        });
        return;
      }
    }
    approvedSubmissions.delete(submitter);
    window.setTimeout(() => {
      if (event.defaultPrevented) return;
      submitter.classList.add("is-loading");
      submitter.setAttribute("aria-busy", "true");
    }, 0);
  });

  document.addEventListener("click", async (event) => {
    const copyButton = event.target.closest("[data-copy-target]");
    if (copyButton) {
      const target = document.querySelector(copyButton.dataset.copyTarget);
      if (!target) return;
      const value = target.value || target.textContent || "";
      try {
        await navigator.clipboard.writeText(value.trim());
        const previous = copyButton.textContent;
        copyButton.textContent = "Скопировано";
        copyButton.dataset.copied = "true";
        window.setTimeout(() => { copyButton.textContent = previous; }, 1600);
        window.setTimeout(() => { delete copyButton.dataset.copied; }, 1600);
      } catch (_) {
        window.getSelection()?.selectAllChildren(target);
      }
      return;
    }

  });
})();
