import { readFile, writeFile } from 'node:fs/promises';

async function replaceExactly(path, before, after) {
  const original = await readFile(path, 'utf8');
  if (original.split(before).length !== 2) throw new Error(`Unexpected editor implementation: ${path}`);
  await writeFile(path, original.replace(before, after));
}

const conversation = '/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-conversation/lib/client.js';
const oldEnter = `if (event !== null && (event.altKey || event.getModifierState("AltGraph") || event.ctrlKey && event.metaKey || event.shiftKey && (event.ctrlKey || event.metaKey))) return true;
				if (event?.shiftKey === true) return false;
				if (event !== null && isComposingEvent(event, recentlyComposing)) return true;
				if (handlers.arbitrate("enter", false) !== "pass") {
					event?.preventDefault();
					return true;
				}
				event?.preventDefault();
				if (event?.repeat === true) return true;
				if (!handlers.canSubmit()) return true;
				handlers.submit(event?.ctrlKey === true || event?.metaKey === true);
				return true;`;
const newEnter = `if (event !== null && isComposingEvent(event, recentlyComposing)) return true;
				return false;`;
await replaceExactly(conversation, oldEnter, newEnter);

const goal = '/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-goal/lib/client.js';
const oldGoal = `(0, react_jsx_runtime.jsx)(_deepseek_ai_dsh_client_ui_primitives.InlineEditor, {
							value: draft,
							label: t("objective.aria"),
							onChange: setDraft,
							onSave: () => {
								handleEdit();
							},
							onCancel: () => {
								setEditing(false);
							}
						})`;
const newGoal = `(0, react_jsx_runtime.jsx)("textarea", {
							className: "gateway-goal-editor",
							value: draft,
							"aria-label": t("objective.aria"),
							autoFocus: true,
							onChange: (event) => setDraft(event.target.value),
							onKeyDown: (event) => {
								if (event.key === "Escape" && !event.nativeEvent.isComposing) {
									event.preventDefault();
									setEditing(false);
								}
							}
						})`;
await replaceExactly(goal, oldGoal, newGoal);
