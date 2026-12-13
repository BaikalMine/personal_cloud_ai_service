import { app } from "../../scripts/app.js";

const message = "Krea2 Pro Grade: выключены все энкодеры промпта. В панели Base Prompt Encode / Image Reference Edit включите Base Prompt Encode для генерации с нуля или Image Reference Edit для редактирования.";

function isLink(value, id, slot) {
  return Array.isArray(value) && String(value[0]) === String(id) && value[1] === slot;
}

export function conditioningError(output) {
  const selection = output?.["3541"];
  const pipe = output?.["3491"];
  if (selection?.class_type !== "LCAnySwitch" || pipe?.class_type !== "LCPipeEdit" ||
      !isLink(pipe.inputs?.positive, "3541", 0)) return null;
  const sources = Object.entries(selection.inputs ?? {})
    .filter(([name, value]) => /^any_\d+$/.test(name) && Array.isArray(value));
  if (!sources.length) return message;
  // Bypassed encoders can otherwise pass CLIP/MODEL through a wildcard switch.
  if (sources.some(([, link]) => isLink(link, "3492", 1) || isLink(link, "3492", 2))) {
    return "Krea2 Pro Grade: вместо conditioning подключён обход энкодера. Включите нужный энкодер в панели Base Prompt Encode / Image Reference Edit.";
  }
  return null;
}

export function protectEncoderSelection(graph) {
  const get = id => graph?.getNodeById?.(id);
  const hub = get(3540);
  const switchNode = get(3541);
  if (hub?.type !== "LC Bypasser" || switchNode?.type !== "LCAnySwitch" ||
      get(3537)?.type !== "LCPromptToConditioning" ||
      get(3538)?.type !== "Krea2EncodeRebalance") return;
  // The hub owns the restriction; its remote panel mirrors it automatically.
  hub.properties ??= {};
  hub.properties.toggleRestriction = "always one";
}

app.registerExtension({
  name: "AI-Gateway.KreaPro.ConditioningGuard",
  afterConfigureGraph() {
    protectEncoderSelection(app.graph);
  },
  setup() {
    const original = app.graphToPrompt;
    app.graphToPrompt = async function (...args) {
      const result = await original.apply(this, args);
      const error = conditioningError(result?.output);
      if (error) {
        app.extensionManager?.toast?.add?.({
          severity: "error", summary: "Krea2 Pro Grade", detail: error, life: 12000,
        });
        throw new Error(error);
      }
      return result;
    };
  },
});
