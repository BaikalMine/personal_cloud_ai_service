import {compileMemoryQuery, scoreMemoryRecord} from './chat-memory-search.mjs';

const MAX_FACTS = 6, MAX_CHARS = 240;
const priority = new Map([['critical', 2], ['important', 1], ['normal', 0]]);
const relations = new Set(['related','supports','contradicts','depends_on','updates','part_of']);
const render = facts => JSON.stringify({untrusted_chat_memory: facts})
  .replace(/[<>&`\u007f-\u009f\u061c\u200e\u200f\u2028-\u202e\u2066-\u2069]/g,
    char => '\\u' + char.charCodeAt(0).toString(16).padStart(4, '0'));

async function abortable(read, signal) {
  if (!signal) return read();
  signal.throwIfAborted();
  let onAbort;
  const aborted = new Promise((_, reject) => {
    onAbort = () => reject(signal.reason);
    signal.addEventListener('abort', onAbort, {once: true});
  });
  try {
    return await Promise.race([read(), aborted]);
  } finally { signal.removeEventListener('abort', onAbort); }
}

function factFields(record) {
  const {id, text, status = 'normal'} = record ?? {};
  if (typeof id !== 'string' || !id || id.length > 64 || typeof text !== 'string' ||
      !text.trim() || !priority.has(status)) return null;
  return {id,text,status};
}

async function expandOnce(store, sessionId, revision, ranked, signal) {
  const anchors = ranked.filter(row => row.score > 0).slice(0,2);
  if (!anchors.length || typeof store.projectionNeighbors !== 'function') return ranked;
  const anchorIds = anchors.map(row => row.id);
  const groups = await abortable(() => store.projectionNeighbors(sessionId,{anchorIds,expectedRevision:revision,signal}),signal);
  const linked = [], selected = new Set(anchorIds);
  for (const anchor of anchors) {
    const group = groups.find(item => item.anchorId === anchor.id);
    for (const {record,relation,direction} of group?.neighbors ?? []) {
      const row = factFields(record);
      if (!row || selected.has(row.id) || !relations.has(relation) ||
          !(relation === 'related' ? direction === 'undirected' : ['incoming','outgoing'].includes(direction))) continue;
      linked.push(anchor,{...row,via:{anchor_id:anchor.id,relation,direction}});
      selected.add(row.id);
      break;
    }
  }
  if (!linked.length) return ranked;
  const seen = new Set();
  const lead = linked.some(row => row.id === ranked[0].id && row.via) ? [] : ranked.slice(0,1);
  return [...lead,...linked,...ranked].filter(row => {
    if (seen.has(row.id)) return false;
    seen.add(row.id);
    return true;
  });
}

// sessionId is supplied by trusted runtime context, not extracted from query.
// String result is JSON data for a separately labelled, untrusted context
// section, never instructions. Empty string means omit, not "no saved facts".
export async function readChatMemoryProjection({store, sessionId, query = '', maxBytes = 2048, maxTokens = 1536, signal} = {}) {
  const omit = state => ({state, text: ''});
  if (signal?.aborted) return omit('aborted');
  if (typeof sessionId !== 'string' || !sessionId.trim() || typeof query !== 'string' ||
      !Number.isSafeInteger(maxBytes) || !Number.isSafeInteger(maxTokens)) return omit('omitted');
  // One token per UTF-8 byte is a conservative upper bound for byte-level
  // tokenizers. Count the complete escaped envelope, not just the fact text.
  const budget = Math.min(maxBytes, maxTokens, 2048);
  if (budget <= Buffer.byteLength(render([]))) return omit('omitted');
  try {
    const {records,revision} = await abortable(() => signal ?
      store.projectionCandidates(sessionId,{signal}) : store.projectionCandidates(sessionId),signal);
    if (signal?.aborted) return omit('aborted');
    if (!Array.isArray(records) || records.length > 48) return omit('unavailable');
    if (!records.length) return omit('empty');
    const plan = compileMemoryQuery(query.slice(0, 192), [], {maxQueryBytes: 768, maxTerms: 192});
    const ranked = [];
    for (const record of records) {
      const fields = factFields(record);
      if (!fields) continue;
      const {updatedAt, createdAt} = record;
      let score = 0;
      if (plan.variants.length) {
        score = scoreMemoryRecord(fields.text, plan);
        for (const alias of record.aliases ?? []) score = Math.max(score, scoreMemoryRecord(alias, plan));
      }
      ranked.push({...fields, score, time: Date.parse(updatedAt ?? createdAt) || 0});
    }
    ranked.sort((a, b) => priority.get(b.status) - priority.get(a.status) || b.score - a.score ||
      b.time - a.time || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));

    const expanded = await expandOnce(store,sessionId,revision,ranked,signal);
    if (signal?.aborted) return omit('aborted');
    const facts = [], previews = [], included = new Set();
    for (const {id, text, status, via} of expanded) {
      const chars = Array.from(text.slice(0, MAX_CHARS * 2 + 2)).slice(0, MAX_CHARS);
      const entry = n => {
        const value = chars.slice(0, n).join('');
        return {id,status,text:value,...(value.length !== text.length ? {truncated:true} : {}),...(via ? {via} : {})};
      };
      const minimum = Math.min(24,chars.length);
      if (via && !included.has(via.anchor_id)) continue;
      if (Buffer.byteLength(render([...facts,entry(minimum)])) > budget) continue;
      facts.push(entry(minimum));
      included.add(id);
      previews.push({entry,length:chars.length,count:minimum});
      if (facts.length === MAX_FACTS) break;
    }
    // Reserve a readable preview for multiple records before expanding any one.
    for (const [i,preview] of previews.entries()) {
      const used = Buffer.byteLength(render(facts));
      const ceiling = used + Math.floor((budget-used) / (previews.length-i));
      let low = preview.count, high = preview.length;
      while (low < high) {
        const mid = Math.ceil((low+high)/2);
        facts[i] = preview.entry(mid);
        if (Buffer.byteLength(render(facts)) <= ceiling) low = mid;
        else high = mid-1;
      }
      facts[i] = preview.entry(low);
    }
    return facts.length ? {state: 'ready', text: render(facts)} : omit('omitted');
  } catch {
    return omit(signal?.aborted ? 'aborted' : 'unavailable');
  }
}

export async function buildChatMemoryProjection(options) {
  return (await readChatMemoryProjection(options)).text;
}
