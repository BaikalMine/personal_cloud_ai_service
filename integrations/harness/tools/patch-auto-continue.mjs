import { readFile, writeFile } from 'node:fs/promises';
import { createHash } from 'node:crypto';

const path=process.argv[2];
if(!path) throw new Error('Supply agent-loop bundle path');
let source=await readFile(path,'utf8');
const hash=createHash('sha256').update(source).digest('hex');
const rc4=hash==='f09f60814d4e96a880f41b9fc3832f33c56a28f954f48810d8439ce83ad6ffa8';
const alpha3=hash==='84b6ac512740d02017ca87bee00e15902f6b2759b4e9c6370c71f0af5a9ee241';
const v022=rc4||hash==='a6fa8e0c7c90191caf5f4a3bb5c624a86e9845cf3c79d020b71420d0e20ae4c1';
if(!v022&&!alpha3&&hash!=='cf57e3ecd487ac5c2553455aaa5cef2c6fb41e6bd61be5aa455675d1d7193033') throw new Error('Unexpected agent-loop version; review before patching');
function replace(oldValue,newValue){if(source.split(oldValue).length!==2)throw new Error('Agent-loop patch location changed');source=source.replace(oldValue,newValue);}
replace('import { randomUUID } from "node:crypto";', 'import { randomUUID, createHash } from "node:crypto";');
const wakeStart='\twakeDriver(wakeAfterAbort = false) {'+(rc4||alpha3?'\n\t\tif (this.lifetimeSignal.aborted) return;':'');
replace(wakeStart+'\n\t\tif (this.phase.kind !== "idle") {', `${wakeStart}
        if (this.phase.kind === "idle") this.gatewayDropPendingContinuation();
\t\tif (this.phase.kind !== "idle") {`);
const cancelStart='\tcancel(cause, options = {}) {'+(rc4||alpha3?'\n\t\ttry {':'');
replace(cancelStart, `\tgatewayDropPendingContinuation() {
        for (let i = this.inbox.nextStep.length - 1; i >= 0; i--) {
            if (this.inbox.nextStep[i]?.source?.kind === "gateway-auto-continue") this.inbox.splice("next-step", i, 1, []);
        }
    }
${cancelStart}
        this.gatewayDropPendingContinuation();`);
replace('\t\tlet turnEnds = null;\n\t\tlet target = "next-turn";', `\t\tlet turnEnds = null;
        let gatewayContinues = 0, gatewayLastHash = null, gatewaySawTool = false;
        const gatewayStarted = Date.now();
        const gatewayStopObserver = this.ctx.on("session/event", (session, event) => {
            if (session === this.session && event.type === "tool/call" && event.data?.turn === turn) gatewaySawTool = true;
        });
\t\tlet target = "next-turn";`);
const indent='\t'.repeat(v022?6:5);
replace(`${indent}const stepEnd = await this.step(decision);\n${indent}if (turnEnds === null || turnEnds.kind !== "max-tokens") turnEnds = stepEnd;`, `\t\t\t\t\tconst stepEnd = await this.step(decision);
                    const hint = this.gatewayLastContinuationHint;
                    const mayContinue = stepEnd?.kind === "max-tokens" && ${v022||alpha3?'this.model.current().provider':'this.options.provider'} === "ollama-local" && !signal.aborted &&
                        !gatewaySawTool && this.inbox.nextStep.length === 0 && this.inbox.nextTurn.length === 0 &&
                        gatewayContinues < 2 && Date.now() - gatewayStarted < 30 * 60 * 1000 && hint && hint.length >= 20 && hint.hash !== gatewayLastHash;
                    if (mayContinue) {
                        gatewayContinues++; gatewayLastHash = hint.hash;
                        this.inject(createUserMessage({ source:{kind:"gateway-auto-continue"}, content:[{type:"text",text:"Автоматическое продолжение: предыдущий ответ прерван лимитом. Продолжи с места остановки, не повторяй уже написанное. Если требуются действия с файлами или внешними системами, сначала проверь текущее состояние; не повторяй выполненные действия."}] }));
                        turnEnds = null;
                    } else if (turnEnds === null || turnEnds.kind !== "max-tokens") turnEnds = stepEnd;`);
replace('\t\t} finally {\n\t\t\ttry {\n\t\t\t\tthis.session.append("turn/end", {', `\t\t} finally {
            gatewayStopObserver();
\t\t\ttry {
\t\t\t\tthis.session.append("turn/end", {`);
replace('\t\t\t\tif (finish.kind === "max-tokens") return { kind: "max-tokens" };', `\t\t\t\tif (finish.kind === "max-tokens") {
                    const visible = message.content.filter(block => block.type === "text").map(block => block.text).join("").trim();
                    this.gatewayLastContinuationHint = { length:visible.length, hash:createHash("sha256").update(visible).digest("hex") };
                    return { kind: "max-tokens" };
                }`);
await writeFile(path,source);
