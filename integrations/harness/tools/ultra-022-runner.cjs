const { setTimeout: delay } = require('node:timers/promises');

(async () => {
  const deadline = Date.now() + 90000;
  let ready = false;
  while (Date.now() < deadline) {
    try {
      const response = await fetch('http://gateway-fixture:3089/harness/', { signal:AbortSignal.timeout(10000) });
      await response.body?.cancel();
      if (response.ok) { ready = true; break; }
    } catch {}
    await delay(1000);
  }
  if (!ready) throw new Error('Synthetic Harness fixture did not become ready');
  const check = process.env.HARNESS_SYNTHETIC_CHECK || 'ultra-images-check.cjs';
  if (!['ultra-images-check.cjs','ultra-choice-check.cjs','ultra-protocol-check.cjs'].includes(check)) throw new Error('Invalid synthetic check');
  require(`/fixture/${check}`);
})().catch(error => { console.error(error); process.exitCode = 1; });
