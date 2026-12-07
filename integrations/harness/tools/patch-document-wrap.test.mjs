import test from 'node:test';
import assert from 'node:assert/strict';
import { enableDocumentWrap } from './patch-document-wrap.mjs';
import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';

const client = `const wrap = state?.wrap === true;
const state0 = { index, split: true, wrap: false, navigated: revision };
const inline = { state, split: false, wrap: false, t, retry: () => {} };
const markdown = { wrap: false }; const actions = { toggledWrap: s => { s.wrap = !s.wrap; } };`;

test('enables wrapping in reviews and inline diffs without changing the toggle', () => {
  const result = enableDocumentWrap(client);
  assert.match(result, /split: true, wrap: true, navigated/);
  assert.match(result, /split: false, wrap: true, t, retry/);
  assert.match(result, /const wrap = state\?\.wrap !== false/);
  assert.match(result, /markdown = \{ wrap: false \}/);
  assert.match(result, /s\.wrap = !s\.wrap/);
  assert.equal(enableDocumentWrap(result), result);
});

test('fails closed when the preview state is missing or ambiguous', () => {
  assert.throws(() => enableDocumentWrap('const wrap = false;'));
  assert.throws(() => enableDocumentWrap(client + '\n' + client));
  assert.throws(() => enableDocumentWrap(client.replace('split: true, wrap: false', 'split: true, other: false')));
});

test('installed review store wraps new tabs and respects manual toggles', { skip: !process.env.DIFF_CLIENT }, () => {
  const source = readFileSync(process.env.DIFF_CLIENT, 'utf8');
  assert.equal(enableDocumentWrap(source), source);
  const start = source.indexOf('function createReviewStore()');
  const end = source.indexOf('\n\t\t//#endregion', start);
  assert.ok(start >= 0 && end > start, 'review store unavailable');
  const create = runInNewContext(`(${source.slice(start, end)})`, {
    _deepseek_ai_dsh_client_store: { defineStore: config => config },
    bucket: (state, id) => state.byTab[id],
  });
  const store = create(), state = store.init();
  store.actions.navigated(state, 'one', 1, 0);
  assert.equal(state.byTab.one.wrap, true);
  store.actions.toggledWrap(state, 'one');
  assert.equal(state.byTab.one.wrap, false);
  store.actions.navigated(state, 'one', 2, 1);
  assert.equal(state.byTab.one.wrap, false);
  store.actions.navigated(state, 'two', 1, 0);
  assert.equal(state.byTab.two.wrap, true);
});
