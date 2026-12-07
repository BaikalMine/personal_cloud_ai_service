import {readFileSync,writeFileSync} from 'node:fs';

const path = process.argv[2] ?? '/opt/harness/node_modules/@deepseek-ai/dsh-api-session-controller/lib/index.js';
const source = readFileSync(path,'utf8');
const before = `ctx.on("session/disposed", (session) => {
				ctx.emit("api-session/removed", session.id);
			});`;
const after = `ctx.on("session/disposed", (session) => {
				// Releasing a live instance does not delete a persisted Session.
				void Promise.resolve().then(async () => {
					const record = await ctx.sessionPersistence.stat(session.id);
					if (ctx.sessions.get(session.id) !== void 0) return;
					if (record?.header.cwd !== void 0) {
						ctx.emit("api-session/added", this.listState.summarizeCold(record));
					} else {
						ctx.emit("api-session/removed", session.id);
					}
				}).catch(() => {
					// Failing to confirm storage is not evidence of deletion.
					ctx.logger.warn("session-controller: could not reconcile a disposed Session with persistence");
				});
			});`;
if (source.includes(after)) process.exit(0);
if (source.split(before).length!==2) throw Error('Unsupported session disposal contract');
writeFileSync(path,source.replace(before,after));
