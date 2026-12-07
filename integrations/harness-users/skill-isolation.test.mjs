// This exact-image check requires temporary volumes and a mock gateway.
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { randomUUID } from 'node:crypto';
import { chown, mkdir, writeFile } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { userIdentity } from '/opt/harness-users/policy.mjs';

assert.equal(process.env.STORY_SKILL_ISOLATION_QA, 'true');
assert.equal(process.env.HARNESS_GATEWAY_URL, 'http://127.0.0.1:8099');
const key = process.env.HARNESS_TENANT_KEY, origin = new URL(process.env.HARNESS_PUBLIC_URL).origin;
let modelCalls = 0;
const fixture = createServer((req, res) => {
  if (req.headers.authorization !== `Bearer ${key}`) { res.writeHead(403).end(); return; }
  if (!/^\/internal\/harness-users\/10[12]\/access$/u.test(req.url)) {
    modelCalls++; res.writeHead(403).end(); return;
  }
  res.writeHead(200, { 'Content-Type': 'application/json' }).end('{"allowed":true}');
});
await new Promise(resolve => fixture.listen(8099, '127.0.0.1', resolve));
const headers = id => ({ Authorization: `Bearer ${key}`, 'X-Harness-User': String(id), Origin: origin });
async function rpc(id, method, request) {
  let res;
  try {
    res = await fetch('http://127.0.0.1:8098/api/' + method, { method: 'POST', signal: AbortSignal.timeout(35000),
      headers: { ...headers(id), 'Content-Type': 'application/json' },
      body: JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method, payload: { args: { request } } }) });
  } catch (error) {
    throw new Error(`Synthetic tenant ${id} RPC ${method} failed`, { cause: error });
  }
  assert.equal(res.status, 200, method);
  const { result } = await res.json();
  assert.equal(result?.ok, true, method + ': ' + JSON.stringify(result?.error));
  return result.value;
}
const ids = [101, 102];
const sessionId = id => `qa-story-user-${id}-${run}`;
const run = randomUUID();
const list = async id => (await rpc(id, 'skills/list', { sessionId: sessionId(id) })).skills;
try {
  for (const id of ids) {
    await rpc(id, 'session/create', { sessionId: sessionId(id), cwd: userIdentity(String(id)).workspace });
    assert.deepEqual((await list(id)).map(skill => skill.name), [], 'Clean user inherited skills');
  }
  const a = userIdentity('101');
  const root = a.data + '/dsh/skills', leaf = root + '/private-synthetic-story';
  await mkdir(leaf, { recursive: true, mode: 0o700 });
  for (const dir of [root, leaf]) await chown(dir, a.uid, a.gid);
  const marker = leaf + '/SKILL.md';
  await writeFile(marker, '---\nname: private-synthetic-story\ndescription: Tenant-owned QA skill\n---\nA synthetic skill.\n', { mode: 0o600, flag: 'wx' });
  await chown(marker, a.uid, a.gid);
  let observed;
  for (let i = 0; i < 15; i++) {
    observed = await list(101);
    if (observed.length) break;
    await delay(350);
  }
  assert.deepEqual(observed.map(skill => skill.name), ['private-synthetic-story']);
  assert.equal(observed[0].modelInvocable, true);
  assert.deepEqual((await list(102)).map(skill => skill.name), [], 'Tenant inherited another user’s skill');
  assert.equal(modelCalls, 0);
  console.log(JSON.stringify({ cleanCatalogsEmpty: true, ownerCanAddSkill: true, otherTenantCannotSeeSkill: true, modelCalls }));
} finally {
  fixture.close();
  fixture.closeAllConnections();
}
