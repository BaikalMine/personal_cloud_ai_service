(() => {
  const bind = ({ root, onAssistant, onEdit }) => {
    const editor = root.querySelector("#dataset-scene-editor");
    if (!editor) return null;
    const fields = editor.querySelector("#dataset-scene-fields");
    const number = editor.querySelector("#dataset-scene-number");
    const text = editor.querySelector("#dataset-scene-text");
    const assist = editor.querySelector("#dataset-scene-assistant");
    const reset = editor.querySelector("#dataset-scene-reset");
    const stock = new Map([...editor.querySelectorAll("template[data-scene-pack]")].map(node => [
      node.dataset.scenePack, [...node.content.children].map(scene => scene.textContent),
    ]));
    const overrides = new Map();
    let activePack = "", range = null, signature = "";
    const key = target => `${target.pack}:${target.number}`;
    const original = target => stock.get(target.pack)?.[target.number - 1] || "";
    const read = target => overrides.get(key(target)) ?? original(target);
    const contains = target => Boolean(range && target?.pack === activePack && target.number >= range.first && target.number <= range.last);
    const selected = () => ({ pack: activePack, number: Number(number.value) });
    const label = target => `Сцена ${target.number}${overrides.has(key(target)) ? " · изменена" : ""}`;
    const syncButtons = target => {
      reset.disabled = !overrides.has(key(target));
      assist.disabled = !read(target).trim();
      if (number.selectedOptions[0]) number.selectedOptions[0].textContent = label(target);
    };
    const selectScene = () => {
      const target = selected();
      text.value = contains(target) ? read(target) : "";
      syncButtons(target);
    };
    const write = (target, value) => {
      if (!contains(target)) return false;
      if (value === original(target)) overrides.delete(key(target));
      else overrides.set(key(target), value);
      if (selected().number === target.number) {
        if (text.value !== value) text.value = value;
        syncButtons(target);
      } else {
        const option = [...number.options].find(option => Number(option.value) === target.number);
        if (option) option.textContent = label(target);
      }
      return true;
    };
    const sync = (pack, nextRange) => {
      const next = `${pack}:${nextRange?.first ?? ""}:${nextRange?.last ?? ""}`;
      if (next === signature) return;
      const previous = selected();
      signature = next; activePack = pack; range = stock.has(pack) ? nextRange : null;
      fields.disabled = !range;
      number.replaceChildren(...(range ? Array.from({ length: range.last - range.first + 1 }, (_, index) => {
        const target = { pack, number: range.first + index };
        return new Option(label(target), target.number);
      }) : []));
      if (contains(previous)) number.value = String(previous.number);
      selectScene();
    };
    const edits = () => range ? Array.from({ length: range.last - range.first + 1 }, (_, index) => ({ pack: activePack, number: range.first + index }))
      .filter(target => overrides.has(key(target))).map(target => ({ number: target.number, text: read(target).trim() })) : [];
    number.addEventListener("change", selectScene);
    text.addEventListener("input", () => { write(selected(), text.value); onEdit(); });
    reset.addEventListener("click", () => { write(selected(), original(selected())); onEdit(); text.focus(); });
    assist.addEventListener("click", () => { if (contains(selected())) onAssistant(selected()); });
    return { sync, edits, read, write, contains, focusAssistant: () => assist.focus({ preventScroll: true }) };
  };
  window.AIGatewayGeneration ||= {};
  window.AIGatewayGeneration.datasetScenes = { bind };
})();
