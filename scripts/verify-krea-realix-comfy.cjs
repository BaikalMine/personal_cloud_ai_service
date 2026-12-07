const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { chromium } = require("@playwright/test");

async function main() {
  const source = path.resolve(process.argv[2] || "artifacts/krea2-realix-qa");
  const variants = (await fs.readdir(source)).filter(file => file.endsWith(".api.json")).sort();
  assert(variants.length > 0, "no API workflow exports");
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    page.on("pageerror", error => console.error("ComfyUI:", error.message));
    await page.route("**/*", route => {
      const request = route.request();
      return request.method() === "GET" && new URL(request.url()).hostname === "127.0.0.1"
        ? route.continue() : route.abort();
    });
    await page.goto("http://127.0.0.1:8188", { waitUntil: "domcontentloaded" });
    await page.waitForFunction(() => {
      const types = window.LiteGraph?.registered_node_types ?? window.comfyAPI?.litegraph?.LiteGraph?.registered_node_types;
      return window.comfyAPI?.app?.app?.canvas && types?.KSampler && types?.AILab_QwenVL_GGUF;
    }, null, { timeout: 45000 });
    for (const file of variants) {
      const input = JSON.parse(await fs.readFile(path.join(source, file), "utf8"));
      const name = file.replace(".api.json", "");
      const roundtrip = await page.evaluate(async input => {
        const { app } = window.comfyAPI.app;
        const LiteGraph = window.LiteGraph ?? window.comfyAPI.litegraph?.LiteGraph;
        const rootGraph = app.rootGraph ?? app.graph;
        const graph = new rootGraph.constructor();
        for (const [id, values] of Object.entries(input)) {
          const node = LiteGraph.createNode(values.class_type);
          if (!node) throw Error("Unregistered node " + values.class_type);
          node.id = Number(id);
          graph.add(node);
        }
        for (const [id, values] of Object.entries(input)) {
          const node = graph.getNodeById(Number(id));
          for (const [key, value] of Object.entries(values.inputs)) {
            const widget = node.widgets?.find(item => item.name === key);
            if (Array.isArray(value)) {
              let slot = node.findInputSlot(key);
              if (slot < 0 && widget && node.convertWidgetToInput) {
                node.convertWidgetToInput(widget);
                slot = node.findInputSlot(key);
              }
              if (slot < 0) throw Error("Unregistered socket " + values.class_type + "." + key);
              const [from, output] = value;
              if (!graph.getNodeById(Number(from)).connect(output, node, slot)) {
                throw Error("Cannot connect " + values.class_type + "." + key);
              }
            } else {
              if (!widget) throw Error("Unregistered widget " + values.class_type + "." + key);
              widget.value = value;
            }
          }
          const seedMode = node.widgets?.find(item => item.name === "control_after_generate");
          if (seedMode && typeof values.inputs.seed === "number") seedMode.value = "fixed";
        }
        graph.arrange();
        const workflow = graph.serialize();
        rootGraph.configure(workflow);
        return { ...(await app.graphToPrompt()), workflow };
      }, input);
      const submitted = roundtrip.output;
      assert.deepEqual(Object.keys(submitted).sort(), Object.keys(input).sort(), name + ": nodes");
      for (const [id, node] of Object.entries(input)) {
        assert.equal(submitted[id].class_type, node.class_type, name + ": node type " + id);
        for (const [key, value] of Object.entries(node.inputs)) {
          assert.deepEqual(submitted[id].inputs[key], value, name + ": " + node.class_type + "." + key);
        }
      }
      await fs.writeFile(path.join(source, name + ".workflow.json"), JSON.stringify(roundtrip.workflow, null, 2) + "\n");
      console.log(name + ": " + Object.keys(input).length + " nodes verified");
    }
  } finally {
    await browser.close();
  }
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
