import { createHash } from 'node:crypto';

const supported = new Set([
  'f09f60814d4e96a880f41b9fc3832f33c56a28f954f48810d8439ce83ad6ffa8',
  '61f93d686d1e29fe6e715758223d9ce00f6dff51ab2b4a89c5f61b7be7785313',
]);
const dispatch = 'const stream = preparedCall?.stream(request) ?? this.loopCtx.llm.stream(request);';
const prepare = 'const toolSet = await this.loopCtx.tools.resolve({';

export function patchAgentLoop(source) {
  if (!supported.has(createHash('sha256').update(source).digest('hex')) || source.split(dispatch).length !== 2 ||
      source.split(prepare).length !== 2) {
    throw new Error('Unsupported rc.4 agent loop for Story M1');
  }
  return source.replace(prepare, `if (this.session.header?.origin !== "subagent") {
			await this.dispatch.waterfall("agent/story-prepare-step", { ...position, signal, modelSelection: selection, messages: claimed }, () => undefined);
			signal.throwIfAborted();
		}
		${prepare}`).replace(dispatch, `let outbound = request;
				if (config.provider === "ollama-local" && this.session.header?.origin !== "subagent") {
					const text = await this.dispatch.waterfall("agent/story-volatile-context", { turn, step, signal }, () => undefined);
					signal.throwIfAborted();
					if (typeof text === "string" && text.length && Buffer.byteLength(text, "utf8") <= 768) {
						const context = createUserMessage({ source: { kind: "story-volatile-context" }, content: [{ type: "text", text }] });
						outbound = markAgentLoopRequest(Object.freeze({ ...request, messages: Object.freeze([...request.messages, deepFreeze(context)]) }));
					}
				}
				const stream = preparedCall?.stream(outbound) ?? this.loopCtx.llm.stream(outbound);`);
}
