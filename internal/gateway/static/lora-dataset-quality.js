(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.AIGatewayLoraQuality = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";
  const valid = q => q?.version === 1 && typeof q.low_detail === "boolean" && Number.isFinite(q.detail_score)
    && Array.isArray(q.colors) && q.colors.length === 192 && q.colors.every(v => Number.isInteger(v) && v >= 0 && v <= 255);
  const key = asset => `${asset.id}:${asset.sha256}`;
  const faceChecked = f => f?.status === "checked" && Number.isInteger(f.count) && f.count >= 0 &&
    (f.count === 0 || (Number.isInteger(f.short_side_px) && f.short_side_px > 0 && Number.isFinite(f.detail_score) && f.detail_score >= 0));
  const distance = (a, b, border = false) => {
    let total = 0, count = 0;
    for (let i = 0; i < 192; i++) {
      const cell = Math.floor(i / 3), x = cell % 8, y = Math.floor(cell / 8);
      if (border && x > 0 && x < 7 && y > 0 && y < 7) continue;
      total += Math.abs(a[i] - b[i]); count++;
    }
    return total / count;
  };
  // Compare only training captions. No text or fingerprints leave the editor.
  const captionAudit = (images, settings) => {
    const notes = new Map(), groups = new Map(), rows = [], frequency = new Map();
    const tokens = text => String(text || "").normalize("NFKC").toLowerCase().match(/[\p{L}\p{N}]+/gu) || [];
    const trigger = new Set(tokens(settings.trigger_word));
    const global = String(settings.global_caption || "").trim();
    const globalKey = tokens(global).join(" ");
    images.forEach((item, index) => {
      if (item.excluded || item.reference_only) return;
      const messages = []; notes.set(item.id, messages);
      if (!String(item.caption || "").trim()) {
        messages.push(global ? "Нет своей подписи: будет использована общая." : "Нет ни покадровой, ни общей подписи.");
        return;
      }
      const words = tokens(item.caption), key = words.join(" ");
      if (!key) { messages.push("В подписи нет слов."); return; }
      if (key === globalKey) messages.push("Подпись повторяет общую.");
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push({ index, messages });
      const distinct = new Set(words.filter(word => !trigger.has(word)));
      if (!distinct.size) messages.push("В подписи только триггер, без описания кадра.");
      rows.push({ distinct, messages });
      for (const word of distinct) frequency.set(word, (frequency.get(word) || 0) + 1);
    });
    for (const group of groups.values()) if (group.length > 1) {
      for (const row of group) row.messages.push(`Та же подпись у кадра ${(group[0] === row ? group[1] : group[0]).index + 1}.`);
    }
    if (groups.size >= 3) for (const { distinct, messages } of rows) {
      let common = 0;
      for (const word of distinct) if (frequency.get(word) >= Math.max(3, Math.ceil(rows.length * .7))) common++;
      if (common >= 3 && common >= distinct.size * .75) messages.push("Почти все слова повторяются в большинстве подписей. Проверьте, описаны ли отличия кадра.");
    }
    return notes;
  };
  const recommendations = (images, assets, results, settings) => {
    const warnings = new Map(), unique = [], seen = new Set();
    const faceNotes = new Map();
    const captions = settings ? captionAudit(images, settings) : new Map();
    let checked = 0, facesChecked = 0, total = 0;
    images.forEach((item, index) => {
      if (item.excluded || item.reference_only) return;
      total++;
      const asset = assets[item.asset_id], q = asset && results.get(key(asset));
      if (!valid(q)) return;
      checked++;
      const notes = [];
      if (settings?.concept_type === "character") {
        const f = q.face;
        if (faceChecked(f)) facesChecked++;
        if (!faceChecked(f)) faceNotes.set(item.id, f
          ? "Проверка лица недоступна. Оцените кадр вручную или повторите проверку."
          : "Лицо ещё не проверено.");
        else if (f.count === 0) notes.push("Детектор не нашёл лицо. Проверьте ракурс и видимость лица.");
        else {
          faceNotes.set(item.id, `Найдено лиц: ${f.count}. Короткая сторона ${f.count > 1 ? "крупнейшего лица" : "лица"}: около ${f.short_side_px} пикс.`);
          if (f.count > 1) notes.push("В кадре несколько лиц. Проверьте, понятен ли главный персонаж.");
          if (f.short_side_px < 96) notes.push("Лицо занимает мало пикселей.");
          if (f.detail_score < 12) notes.push("В области лица мало деталей. Проверьте резкость лица.");
        }
      }
      if (q.low_detail) notes.push("Мало мелких деталей. Проверьте резкость в полном размере; для мягкого света или простого фона это может быть нормально.");
      const earlier = unique.find(other => other.asset.sha256 !== asset.sha256
        && Math.abs(Math.log((asset.width / asset.height) / (other.asset.width / other.asset.height))) < .08
        && distance(q.colors, other.q.colors) < 6);
      if (earlier) notes.push(`Похожие цвета и композиция с кадром ${earlier.index + 1}. Сравните, нужен ли в наборе каждый из них.`);
      warnings.set(item.id, notes);
      if (!seen.has(asset.sha256)) { unique.push({ asset, q, index }); seen.add(asset.sha256); }
    });
    // Compare border colors only. This does not identify the actual background,
    // faces, objects, or semantic duplicates. Exact duplicates do not vote twice.
    let background = false;
    if (unique.length >= 3) background = unique.some(candidate => unique.filter(other => distance(candidate.q.colors, other.q.colors, true) < 10).length >= Math.max(3, Math.ceil(unique.length * .7)));
    for (const [id, messages] of captions) if (messages.length) warnings.set(id, [...(warnings.get(id) || []), ...messages]);
    return { warnings, faceNotes, checked, facesChecked, total, background };
  };
  const createInspector = ({ request, onChange = () => {} }) => {
    const state = { running: false, hasRun: false, processed: 0, total: 0, error: "", cancelled: false, results: new Map() };
    let abort, epoch = 0;
    const cancel = () => { if (state.running) { state.cancelled = true; abort?.abort(); onChange(); } };
    const reset = (assets = {}) => {
      epoch++; abort?.abort(); abort = null;
      Object.assign(state, { running: false, hasRun: false, processed: 0, total: 0, error: "", cancelled: false }); state.results.clear();
      for (const asset of Object.values(assets)) if (valid(asset.quality)) state.results.set(key(asset), asset.quality);
      state.hasRun = state.results.size > 0; onChange();
    };
    const run = async (images, assets, concept) => {
      if (state.running) return;
      const mine = ++epoch;
      abort = new AbortController(); const signal = abort.signal;
      const unique = new Map();
      for (const item of images) if (!item.excluded && !item.reference_only && assets[item.asset_id]) { const asset = assets[item.asset_id]; unique.set(key(asset), { ...asset }); }
      const pending = [...unique.values()].filter(asset => {
        const q = state.results.get(key(asset));
        return !valid(q) || (concept === "character" && !faceChecked(q.face));
      });
      Object.assign(state, { running: true, hasRun: true, processed: unique.size - pending.length, total: unique.size, error: "", cancelled: false }); onChange();
      try {
        for (const asset of pending) {
          if (signal.aborted) break;
          const response = await request(asset.id, signal, concept);
          if (mine !== epoch || signal.aborted) return;
          if (response.asset_id !== asset.id || response.sha256 !== asset.sha256 || !valid(response.quality)) throw new Error("Получен неполный результат проверки. Повторите проверку.");
          state.results.set(key(asset), response.quality); state.processed++; onChange();
        }
      } catch (error) {
        if (mine === epoch && !signal.aborted) state.error = error.message || "Проверка не удалась. Повторите её.";
      } finally {
        if (mine === epoch) { state.running = false; abort = null; onChange(); }
      }
    };
    return { state, run, cancel, reset };
  };
  return { valid, distance, recommendations, captionAudit, createInspector };
});
