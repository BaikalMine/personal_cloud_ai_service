import assert from 'node:assert/strict';

const before = `	const assembler = new BlockAssembler();
	const messages = [...input.messages, deepFreeze({
		role: "user",
		content: [{
			type: "text",
			text: COMPACTION_INSTRUCTION
		}]
	})];
	const options = {
		provider: target.provider,
		model: target.model,
		messages,
		toolHistory: agent.session.toolHistory(),
		...input.tools === void 0 ? {} : { tools: [...input.tools] },
		maxTokens: config.maxTokens,
		sessionId: agent.session.id,
		purpose: "compaction",
		...signal === void 0 ? {} : { signal }
	};
	for await (const chunk of ctx.llm.stream(options)) assembler.push(chunk);
	const error = finishError(assembler.finish);`;

const after = `	const options = {
		provider: target.provider,
		model: target.model,
		toolHistory: agent.session.toolHistory(),
		...input.tools === void 0 ? {} : { tools: [...input.tools] },
		maxTokens: config.maxTokens,
		sessionId: agent.session.id,
		purpose: "compaction",
		...signal === void 0 ? {} : { signal }
	};
	const summarizeAttempt = async (instruction) => {
		signal?.throwIfAborted();
		const assembler = new BlockAssembler();
		const messages = [...input.messages, deepFreeze({
			role: "user",
			content: [{ type: "text", text: instruction }]
		})];
		for await (const chunk of ctx.llm.stream({ ...options, messages })) assembler.push(chunk);
		signal?.throwIfAborted();
		return assembler;
	};
	let assembler = await summarizeAttempt(COMPACTION_INSTRUCTION);
	if (assembler.finish.kind === "max-tokens") {
		const targetTokens = Math.max(1, Math.min(1024, Math.floor(config.maxTokens / 4)));
		const brief = "\\n\\nFor this shorter checkpoint, keep the same section headings and aim for at most " + targetTokens +
			" output tokens. Use one terse bullet per section when possible. Prioritize the latest direct user request and what it authorizes changing, current state, unresolved blockers, and the next step. Keep only facts and exact references needed to resume; omit incidental history, long quotes, and logs.";
		assembler = await summarizeAttempt(COMPACTION_INSTRUCTION + brief);
	}
	const error = finishError(assembler.finish);`;

export function patchCompactionRetry(source) {
  assert.equal(source.split(before).length, 2, 'Unexpected alpha.3 compaction summarizer; recheck the retry patch');
  return source.replace(before, () => after).replace('through a direct one-shot', 'through a direct');
}
