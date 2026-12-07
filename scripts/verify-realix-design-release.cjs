const assert = require("node:assert/strict");
const { chromium, request } = require("@playwright/test");
const { chooseWorkflow } = require("../tests/ui/helpers.cjs");

const origin = "http://127.0.0.1:8090";
const headers = { Origin: origin };
const account = process.env.GATEWAY_RELEASE_SMOKE_USER;
const admin = process.env.GATEWAY_RELEASE_SMOKE_ADMIN;
const password = process.env.RELAY_SMOKE_PASSWORD;
const monitoringOnly = process.env.GATEWAY_RELEASE_WINDOWS_MONITORING === "1";
delete process.env.RELAY_SMOKE_PASSWORD;

async function login(api, name) {
  const result = await api.post(origin + "/login", { headers, form: { login: name, password }, maxRedirects: 0 });
  assert.ok([302, 303].includes(result.status()), "test login failed");
}

async function verifyWindowsMonitoring() {
  const api = await request.newContext();
  try {
    await login(api, admin);
    const end = Date.now() + 120_000;
    let observation = {};
    do {
      const response = await api.get(origin + "/admin/operations/overview", { headers: { Accept: "application/json" } });
      assert.equal(response.status(), 200, "operations request failed");
      const state = await response.json();
      const data = state.system?.windows_resources;
      const html = state.snapshot_html || "";
      const volumes = (data?.volumes || []).filter(v => v.total_bytes > 0 && v.free_bytes >= 0 && v.free_bytes <= v.total_bytes);
      const disks = (data?.physical_disks || []).filter(d => d.read_bytes_total > 0 &&
        Number.isFinite(d.read_bytes_per_second) && d.read_bytes_per_second >= 0 && d.read_interval_seconds > 0);
      const groups = (data?.workloads || []).filter(g => g.process_count > 0 &&
        (g.working_set_bytes > 0 || g.private_bytes > 0));
      observation = { volumes: volumes.length, disks: disks.length, groups: groups.length, stale: data?.stale ?? null };
      if (!data?.stale && volumes.length && disks.length && groups.length &&
          ["data-host-volumes", "data-host-disk-reads", "data-host-processes"].every(marker => html.includes(marker)) &&
          html.includes("свободно") && html.includes("/с") && html.includes("в ОЗУ")) {
        const gib = n => Math.round(n / 2 ** 30 * 10) / 10;
        console.log(JSON.stringify({
          volumes: volumes.map(v => ({ drive: v.drive, freeGiB: gib(v.free_bytes), totalGiB: gib(v.total_bytes) })),
          disks: disks.map(d => ({ number: d.disk_number, bus: d.bus, bytesPerSecond: d.read_bytes_per_second, intervalSeconds: d.read_interval_seconds })),
          groups: groups.map(g => ({ group: g.group, workingSetMiB: Math.round((g.working_set_bytes || 0) / 2 ** 20) })),
        }));
        return;
      }
      await new Promise(resolve => setTimeout(resolve, 4000));
    } while (Date.now() < end);
    throw Error("Windows metrics did not reach the admin panel: " + JSON.stringify(observation));
  } finally {
    await api.dispose();
  }
}

async function main() {
  if (monitoringOnly) {
    assert.ok(admin && password, "missing disposable admin credentials");
    return verifyWindowsMonitoring();
  }
  assert.ok(account && admin && password, "missing disposable smoke credentials");
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const context = await browser.newContext({ serviceWorkers: "block", viewport: { width: 390, height: 844 } });
    await login(context.request, account);
    const page = await context.newPage();
    await page.route("**/*", route => {
      const url = new URL(route.request().url());
      return url.origin === origin && route.request().method() === "GET" ? route.continue() : route.abort();
    });
    const loaded = await page.goto(origin + "/generate?draft=none");
    assert.equal(loaded.status(), 200);
    await chooseWorkflow(page, "krea2-realix-local");
    const fields = page.locator("#generation-form");
    assert.equal(await fields.locator("#generation-upscale-denoise").inputValue(), "0.18");
    assert.equal(await fields.locator("#generation-auto-denoise").isChecked(), false);
    assert.equal(await page.locator("[data-studio-settings-tab]").count(), 6);
    const form = {
      csrf: await fields.locator('[name="csrf"]').inputValue(),
      model: await page.locator("#generation-model").inputValue(),
      template_id: "text-to-image",
      generation_workflow: "krea2-realix-local",
      positive_prompt: "A cobalt ceramic vase with soft light, realistic product photo.",
      seed: "42", width: "1024", height: "1536", aspect_ratio: "custom",
      base_megapixels: "0.75", output_megapixels: "1.5", dimension_multiple: "16",
      steps: "8", cfg: "1", denoise: "1", sampler: "euler", scheduler: "simple",
      upscale_steps: "6", upscale_sampler: "euler", upscale_denoise: "0.18", loras_configured: "true",
      krea_realix_face: "true", krea_realix_lut: "true",
    };
    const response = await context.request.post(origin + "/generate/preflight", { headers, form });
    const payload = await response.json();
    assert.ok(response.ok() && payload.ok,
      "Realix live preflight: " + (payload.checks || []).filter(c => c.level === "error").map(c => c.message).join("; ").slice(0, 500));
    await chooseWorkflow(page, "photoflow-krea2");
    assert.equal(await fields.locator('[name="krea_refine_seed"]').isDisabled(), true);
    await chooseWorkflow(page, "krea2-pro");
    assert.equal(await fields.locator('[name="krea_pro_upscaler"]').inputValue(), "none");
    const css = await context.request.get(origin + "/static/task-filters.css");
    assert.equal(css.status(), 200);
    await context.close();
    console.log("Production Studio: Realix preflight, 0.18, six tabs, PhotoFlow isolation and Pro no upscaler.");
  } finally {
    await browser.close();
  }
  const api = await request.newContext();
  try {
    await login(api, admin);
    const dashboard = await api.get(origin + "/admin");
    assert.equal(dashboard.status(), 200);
    const html = await dashboard.text();
    assert.ok(html.includes("host-gpu-owner") && html.includes("host-details") && html.includes("host-meters"),
      "operations resource panels not found");
    const overview = await api.get(origin + "/admin/operations/overview", { headers: { Accept: "application/json" } });
    assert.equal(overview.status(), 200);
    const state = await overview.json();
    assert.ok(state.system?.gpu_owner, "GPU ownership not present in operations snapshot");
    console.log("Production admin: resource layout and live GPU ownership are available.");
  } finally {
    await api.dispose();
  }
}

main().catch(error => { console.error(error.message); process.exitCode = 1; });
