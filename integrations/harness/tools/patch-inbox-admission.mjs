import { readFile, writeFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';

const beforePreparation = `\tasync preStep(target, position) {
\t\t/* v8 ignore next -- private callers establish the running phase before proposing a step */`;
const afterPreparation = `\tasync preStep(target, position) {
\t\t// gateway-inbox-admission: park claimed input if preparation does not enter.
\t\tconst pending = [
\t\t\t...this.inbox.nextStep.map((message) => ({ target: "next-step", message })),
\t\t\t...target === "next-turn" ? this.inbox.nextTurn.slice(0, 1).map((message) => ({ target: "next-turn", message })) : []
\t\t];
\t\tconst restore = (cause) => {
\t\t\ttry {
\t\t\t\tconst admitted = new Set(this.session.snapshotEvents().filter((event) => event.type === "user/message").map((event) => event.data.id));
\t\t\t\tconst offsets = { "next-step": 0, "next-turn": 0 };
\t\t\t\tfor (const { target, message } of pending) {
\t\t\t\t\tif (admitted.has(message.id)) continue;
\t\t\t\t\tconst rows = target === "next-step" ? this.inbox.nextStep : this.inbox.nextTurn;
\t\t\t\t\tconst index = rows.findIndex((item) => item.id === message.id);
\t\t\t\t\tif (index >= 0) { offsets[target] = index + 1; continue; }
\t\t\t\t\tif (this.inbox.nextStep.some((item) => item.id === message.id) || this.inbox.nextTurn.some((item) => item.id === message.id)) continue;
\t\t\t\t\tthis.inbox.splice(target, offsets[target], 0, [message]);
\t\t\t\t\toffsets[target]++;
\t\t\t\t}
\t\t\t} catch (error) {
\t\t\t\tif (cause !== void 0) throw new AggregateError([cause, error], "Inbox admission failed and claimed input could not be restored", { cause });
\t\t\t\tthrow error;
\t\t\t}
\t\t};
\t\ttry {
\t\t\tconst decision = await this.gatewayPrepareInboxStep(target, position);
\t\t\tif (decision.kind === "reject") restore();
\t\t\treturn decision;
\t\t} catch (error) {
\t\t\trestore(error);
\t\t\tthrow error;
\t\t}
\t}
\tasync gatewayPrepareInboxStep(target, position) {
\t\t/* v8 ignore next -- private callers establish the running phase before proposing a step */`;

const count = (source, anchor) => source.split(anchor).length - 1;

export function patchInboxAdmission(source) {
  const durableInbox = source.includes('returnClaims() {') && source.includes('claimDiscarded = false;');
  const after = durableInbox
    ? afterPreparation.replace('\t\tconst restore = (cause) => {', '\t\tconst restore = (cause) => {\n\t\t\tif (this.inbox.claimDiscarded) return;')
    : afterPreparation;
  const patched = source.includes('gateway-inbox-admission:');
  if (count(source, patched ? after : beforePreparation) !== 1 || count(source, patched ? beforePreparation : after) !== 0) {
    throw new Error('Unexpected Harness inbox admission implementation; update not applied');
  }
  // Validate the claim and admission semantics even on an idempotent invocation.
  for (const anchor of [
    'const claimed = this.inbox.claim(target, position.turn);',
    'const claimed = this.mutate("next-step", 0, this.nextStep.length, [], false);',
    'if (target === "next-turn") claimed.push(...this.mutate("next-turn", 0, 1, [], false));',
    'else this.session.append("user/message", message, { surfaceOp: "append" });',
  ]) {
    if (count(source, anchor) !== 1) throw new Error('Unexpected Harness inbox claim semantics; update not applied');
  }
  return patched ? source : source.replace(beforePreparation, after);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const path = process.argv[2];
  if (!path) throw new Error('Supply the Harness agent-loop bundle path');
  const original = await readFile(path, 'utf8');
  const updated = patchInboxAdmission(original);
  if (updated !== original) await writeFile(path, updated);
}
