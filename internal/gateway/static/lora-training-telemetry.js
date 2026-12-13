(() => {
  const number = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 2 });
  const lossNumber = new Intl.NumberFormat("ru-RU", { maximumSignificantDigits: 4 });
  const clock = new Intl.DateTimeFormat("ru-RU", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const element = (tag, text, className) => {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text) node.textContent = text;
    return node;
  };
  const eta = seconds => {
    if (!Number.isFinite(seconds) || seconds <= 0 || seconds > 7 * 86400) return "";
    const minutes = Math.ceil(seconds / 60), hours = Math.floor(minutes / 60);
    return minutes === 1 ? "меньше минуты" : hours ? `${hours} ч ${minutes % 60} мин` : `${minutes} мин`;
  };
  const countOK = (count, total) => Number.isInteger(count) && Number.isInteger(total) && total > 0 && count >= 0 && count <= total;
  const phaseNames = {
    prepare: "Подготовка", images: "Кэш изображений", captions: "Кэш подписей", train: "Обучение",
    verify: "Проверка весов", render: "Тестовые кадры", review: "Оценка кадров", publish: "Публикация",
  };
  const outcomes = { completed: "Готово", failed: "Ошибка", cancelled: "Остановлено", current: "В работе", pending: "В плане", skipped: "Не выполнялся", unknown: "Нет итога" };
  const phaseUnit = { train: "шагов", images: "фото", captions: "подписей", render: "кадров" };
  const duration = (from, until) => {
    if (!Number.isFinite(from) || !Number.isFinite(until) || until < from) return "";
    const seconds = Math.floor((until - from) / 1000);
    if (seconds < 60) return `${seconds} с`;
    const minutes = Math.floor(seconds / 60);
    return minutes < 60 ? `${minutes} мин` : `${Math.floor(minutes / 60)} ч ${minutes % 60} мин`;
  };
  const phaseRows = (job) => {
    const run = job.training_run;
    if (!Array.isArray(run?.phases) || !run.phases.length) return [];
    const recorded = new Map(run.phases.map(phase => [phase.key, phase]));
    const comparisons = run.comparison_planned || recorded.has("render") || recorded.has("review");
    const keys = Object.keys(phaseNames).filter(key => comparisons || (key !== "render" && key !== "review"));
    const ended = ["completed", "failed", "cancelled"].includes(job.state);
    return keys.map(key => {
      const phase = recorded.get(key);
      return { key, ...phase, state: phase?.outcome || (phase ? (ended ? "unknown" : "current") : (ended ? "skipped" : "pending")) };
    });
  };

  const progress = job => {
    const comparison = job.training_comparison;
    const rows = phaseRows(job), current = rows.find(row => row.state === "current");
    const startedAt = Date.parse(current?.started_at), activityAt = Date.parse(current?.activity_at);
    const inStage = duration(startedAt, Date.now());
    const quiet = Number.isFinite(activityAt) && Date.now() - activityAt > 90_000;
    const phaseStats = inStage ? [["На этапе", inStage]] : [];
    const note = quiet ? `Нет новых сообщений от этапа: ${duration(activityAt, Date.now())}.` : "";
    if (job.state === "running" && comparison?.live && countOK(comparison.completed, comparison.total)) {
      if (current?.key === "review") return {
        label: "Оценка кадров", percent: null, ariaLabel: "Оценка тестовых кадров",
        stats: [["Кадры готовы", `${comparison.completed} / ${comparison.total}`], ...phaseStats], note,
      };
      const started = comparison.completed < comparison.total && Number.isInteger(comparison.active_step) && comparison.active_step > 0;
      const label = started ? `Кадр ${comparison.completed + 1} из ${comparison.total}` : `Кадры: ${comparison.completed} из ${comparison.total}`;
      return {
        label, percent: Math.floor(100 * comparison.completed / comparison.total), ariaLabel: "Прогресс тестовых кадров",
        stats: [["Кадры готовы", `${comparison.completed} / ${comparison.total}`],
          ...(started ? [["Текущий чекпойнт", `Шаг ${comparison.active_step}`]] : []), ...phaseStats], note,
      };
    }
    if (job.state !== "running" || !countOK(job.training_step, job.training_total_steps)) {
      if (!current) return null;
      const counted = countOK(current.done, current.total);
      const unit = phaseUnit[current.key];
      return {
        label: counted && unit ? `${current.done} из ${current.total} ${unit}` : `Этап ${rows.indexOf(current) + 1} из ${rows.length}`,
        percent: counted ? Math.floor(100 * current.done / current.total) : null,
        ariaLabel: phaseNames[current.key], stats: phaseStats, note,
      };
    }
    const step = job.training_step, total = job.training_total_steps, sample = job.training_telemetry;
    const seconds = sample?.seconds_per_step, updated = Date.parse(sample?.observed_at);
    const stats = [];
    const run = job.training_run;
    if (countOK(run?.epoch, run?.epochs) && run.epoch > 0) stats.push(["Эпоха", `${run.epoch} из ${run.epochs}`]);
    if (Number.isFinite(seconds) && seconds > 0) {
      stats.push(["Темп", seconds >= 1 ? `${number.format(seconds)} с/шаг` : `${number.format(1 / seconds)} шаг/с`]);
      const fresh = Number.isFinite(updated) && Date.now() - updated <= Math.max(60, 3 * seconds) * 1000;
      const remaining = fresh && step >= 3 ? eta((total - step) * seconds) : "";
      if (remaining) stats.push(["До конца обучения", remaining]);
    }
    if (Number.isFinite(updated)) stats.push(["Последний шаг", clock.format(updated)]);
    stats.push(...phaseStats);
    return {
      label: `Шаг ${step} из ${total}`, percent: Math.floor(100 * step / total),
      ariaLabel: "Прогресс шагов обучения", stats, note,
    };
  };

  const renderStats = (container, phase) => {
    const stats = phase?.stats || [];
    const key = JSON.stringify(stats);
    if (container.dataset.statsKey === key) return;
    container.dataset.statsKey = key;
    container.hidden = !stats.length;
    container.replaceChildren(...stats.map(([label, value]) => {
      const group = element("div");
      group.append(element("dt", label), element("dd", value));
      return group;
    }));
  };

  const renderRun = (container, job) => {
    const rows = phaseRows(job);
    if (!rows.length) {
      container.hidden = true;
      return;
    }
    const rendered = rows.map(row => {
      const time = duration(Date.parse(row.started_at), row.state === "current" ? Date.now() : Date.parse(row.finished_at));
      const unit = phaseUnit[row.key];
      const incompleteSample = row.state === "completed" && row.done < row.total;
      const count = unit && countOK(row.done, row.total) ? `${incompleteSample ? "Замер: " : ""}${row.done}/${row.total} ${unit}` : "";
      return [row.key, row.state, [count, time].filter(Boolean).join(" · ")];
    });
    container.hidden = false;
    const key = JSON.stringify(rendered);
    if (key === container.dataset.runKey) return;
    container.dataset.runKey = key;
    container.firstElementChild.textContent = `Этапы прогона · ${rows.filter(row => row.state === "completed").length} из ${rows.length} завершено`;
    container.lastElementChild.replaceChildren(...rendered.map(([id, state, values]) => {
      const row = element("li");
      row.dataset.phaseState = state;
      if (state === "current") row.setAttribute("aria-current", "step");
      row.append(element("strong", phaseNames[id]), element("span", outcomes[state] || "Нет данных"));
      if (values) row.append(element("small", values));
      return row;
    }));
  };

  const createRunPanel = () => {
    const panel = element("details", "", "lora-run-phases");
    panel.open = window.matchMedia("(min-width: 761px)").matches;
    panel.append(element("summary"), element("ol"));
    return panel;
  };

  const svgNode = (tag, attrs) => {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    Object.entries(attrs).forEach(([key, value]) => node.setAttribute(key, value));
    return node;
  };

  const renderLoss = (container, sample) => {
    const key = JSON.stringify([sample?.step, sample?.average_loss, sample?.loss_history]);
    if (container.dataset.lossKey === key) return;
    container.dataset.lossKey = key;
    const previous = container.querySelector(".lora-training-metrics");
    const points = (Array.isArray(sample?.loss_history) ? sample.loss_history : []).filter(point =>
      countOK(point?.step, sample.total_steps) && Number.isFinite(point.loss) && point.loss >= 0);
    const latest = Number.isFinite(sample?.average_loss) && sample.average_loss >= 0 ? sample.average_loss : points.at(-1)?.loss;
    if (latest === undefined) {
      previous?.remove();
      return;
    }
    const panel = element("section", "", "lora-training-metrics");
    const head = element("div", "", "lora-telemetry-heading");
    head.append(element("h3", "Средний loss"), element("strong", lossNumber.format(latest)));
    panel.append(head);
    if (Number.isInteger(sample?.step)) panel.append(element("p", `Последний замер · шаг ${sample.step}`, "lora-loss-latest"));
    if (points.length >= 2) {
      const min = Math.min(...points.map(p => p.loss)), max = Math.max(...points.map(p => p.loss));
      const low = max > min ? min : Math.max(0, min - 0.01), high = max > min ? max : max + 0.01;
      const first = points[0].step, last = points.at(-1).step;
      const x = p => 3 + 394 * (p.step - first) / Math.max(1, last - first);
      const y = p => 99 - 96 * (p.loss - low) / (high - low);
      const plot = element("div", "", "lora-loss-plot");
      const ticks = element("div", "", "lora-loss-y");
      [high, (low + high) / 2, low].forEach(value => ticks.append(element("span", lossNumber.format(value))));
      ticks.setAttribute("aria-hidden", "true");
      const chart = svgNode("svg", {
        viewBox: "0 0 400 102", preserveAspectRatio: "none", role: "img",
        "aria-label": `График среднего loss: шаги ${first}–${last}`,
      });
      [3, 51, 99].forEach(h => chart.append(svgNode("line", { x1: 0, x2: 400, y1: h, y2: h, class: "lora-loss-grid" })));
      chart.append(svgNode("polyline", {
        points: points.map(p => `${x(p)},${y(p)}`).join(" "), class: "lora-loss-line",
      }));
      const cursor = svgNode("line", { y1: 3, y2: 99, class: "lora-loss-cursor" });
      chart.append(cursor);
      plot.append(ticks, chart);
      const steps = element("div", "", "lora-loss-x");
      steps.append(element("span", `Шаг ${first}`), element("span", String(last)));
      steps.setAttribute("aria-hidden", "true");
      const inspect = element("div", "", "lora-loss-inspect");
      const range = element("input");
      range.type = "range"; range.min = 0; range.max = points.length - 1; range.step = 1;
      range.setAttribute("aria-label", "Шаг на графике loss");
      const selected = previous?.dataset.lossStep;
      const picked = selected === undefined ? -1 : points.findIndex(point => point.step === Number(selected));
      if (picked !== -1) panel.dataset.lossStep = selected;
      range.value = picked !== -1 ? picked : points.length - 1;
      const readout = element("output");
      const show = idx => {
        const point = points[idx];
        const label = `Шаг ${point.step} · ${lossNumber.format(point.loss)}`;
        readout.textContent = label;
        range.setAttribute("aria-valuetext", label);
        cursor.setAttribute("x1", x(point)); cursor.setAttribute("x2", x(point));
      };
      range.addEventListener("input", () => { panel.dataset.lossStep = points[Number(range.value)].step; show(Number(range.value)); });
      show(Number(range.value));
      inspect.append(range, readout);
      panel.append(plot, steps, inspect);
    }
    const focused = previous?.contains(document.activeElement);
    if (previous) previous.replaceWith(panel);
    else container.prepend(panel);
    if (focused) panel.querySelector("input")?.focus({ preventScroll: true });
  };

  const supportedFrame = url => typeof url === "string" && /^\/api\/lora-training\/checkpoint-versions\/[\w-]+\/frames\/\d+\/\d+$/.test(url);
  const renderFrames = (container, comparison) => {
    const frames = (Array.isArray(comparison?.frames) ? comparison.frames : [])
      .filter(item => Number.isInteger(item?.step) && Number.isInteger(item?.case) && supportedFrame(item.url));
    if (!frames.length && supportedFrame(comparison?.preview_url)) frames.push({ step: comparison.last_step, case: 0, url: comparison.preview_url });
    const key = JSON.stringify(frames);
    if (container.dataset.framesKey === key) return;
    container.dataset.framesKey = key;
    let panel = container.querySelector(".lora-training-samples");
    if (!frames.length) {
      panel?.remove();
      return;
    }
    if (!panel) {
      panel = element("section", "", "lora-training-samples");
      panel.append(element("h3", "Тестовые кадры"), element("div", "", "lora-training-sample-controls"));
      const figure = element("figure", "", "lora-training-frame");
      const link = element("a");
      link.target = "_blank"; link.rel = "noopener";
      link.setAttribute("aria-label", "Открыть тестовый кадр");
      const image = element("img");
      image.loading = "lazy";
      image.alt = "Тестовый кадр";
      link.append(image);
      figure.append(link, element("figcaption", "", "muted"));
      panel.append(figure);
      container.append(panel);
    }
    const controls = panel.querySelector(".lora-training-sample-controls");
    const link = panel.querySelector("a"), image = link.firstElementChild, caption = panel.querySelector("figcaption");
    const update = () => {
      const last = frames.at(-1);
      const chosenStep = frames.some(f => f.step === Number(panel.dataset.step)) ? Number(panel.dataset.step) : last.step;
      const atStep = frames.filter(f => f.step === chosenStep).sort((a, b) => a.case - b.case);
      const frame = atStep.find(f => f.case === Number(panel.dataset.case)) ??
        (panel.dataset.step === undefined && last.step === chosenStep ? last : atStep[0]);
      const columns = [
        ["Чекпойнт", [...new Set(frames.map(f => f.step))].sort((a, b) => a - b), chosenStep, "step", "Шаг"],
        ["Тест", atStep.map(f => f.case), frame.case, "case", "Тест"],
      ];
      const focusKey = controls.contains(document.activeElement) ? document.activeElement.name : "";
      controls.replaceChildren();
      for (const [label, items, current, field, prefix] of columns) {
        if (items.length < 2) continue;
        const group = element("label");
        const select = element("select");
        select.name = field;
        select.append(...items.map(item => new Option(`${prefix} ${item}`, item)));
        select.value = current;
        select.addEventListener("change", () => {
          panel.dataset.step = field === "step" ? select.value : chosenStep;
          if (field === "case") panel.dataset.case = select.value;
          update();
          controls.querySelector(`[name="${field}"]`)?.focus({ preventScroll: true });
        });
        group.append(element("span", label), select);
        controls.append(group);
      }
      if (focusKey) controls.querySelector(`[name="${focusKey}"]`)?.focus({ preventScroll: true });
      if (link.getAttribute("href") !== frame.url) {
        link.href = frame.url;
        image.src = frame.url;
      }
      caption.textContent = `Шаг ${frame.step}${frame.case ? ` · тест ${frame.case}` : ""}`;
    };
    update();
  };

  const renderDetails = (container, job) => {
    container.classList.add("lora-training-observation");
    renderLoss(container, job.training_telemetry);
    renderFrames(container, job.training_comparison);
    container.hidden = !container.childElementCount;
  };

  window.AIGatewayLoraTelemetry = { progress, renderStats, renderDetails, renderRun, createRunPanel };
})();
