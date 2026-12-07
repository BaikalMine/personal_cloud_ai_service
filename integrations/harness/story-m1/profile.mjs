import { createStoryFileVerifier, registerStoryCheckpoint } from './checkpoint.mjs';

// Reserve more than the UTF-8 byte cap plus the role framing. Leave enough
// space for the adapter's already negotiated completion budget.
export function storyCapacity(meter, session) {
  const header = session.requestHeader(), { contextWindow } = session.requestContext() ?? {};
  const output = header?.config.maxTokens;
  if (!Number.isSafeInteger(contextWindow) || !Number.isSafeInteger(output) || output < 1) return false;
  const { totalTokens } = meter.measure(session, header);
  return Number.isFinite(totalTokens) && totalTokens + output + 832 < contextWindow;
}

export async function registerIsolatedStoryM1(ctx) {
  if (process.env.HARNESS_STORY_M1 !== 'isolated-v2') return;
  if (process.env.DSH_HOME !== '/story-m1-qa/dsh' || process.env.HARNESS_WORKSPACE !== '/workspace') {
    throw new Error('Story M1 requires the disposable QA profile');
  }
  return ctx.plugin({ inject: ['tools', 'fs', 'workingDirectory', 'tokenMeter'], apply: scope => registerStoryCheckpoint(scope, {
    verifyFile: createStoryFileVerifier(scope, '/workspace'),
    hasCapacity: session => storyCapacity(scope.tokenMeter, session),
  }) });
}
