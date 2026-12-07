import { createStoryFileVerifier, registerStoryCheckpoint } from './checkpoint.mjs';
import { storyCapacity } from './profile.mjs';

export async function registerAdminStoryM1(ctx) {
  if (process.env.HARNESS_STORY_M1 !== 'admin-v2') return;
  if (process.env.DSH_HOME !== '/data/dsh' || process.env.HARNESS_WORKSPACE !== '/workspace' ||
      process.env.HARNESS_USER_MODE === 'true' || process.env.HARNESS_TENANT_KEY) {
    throw new Error('Story M1 admin opt-in requires the admin profile, not a tenant profile');
  }
  return ctx.plugin({ inject: ['tools', 'fs', 'workingDirectory', 'tokenMeter'], apply: scope => registerStoryCheckpoint(scope, {
    verifyFile: createStoryFileVerifier(scope, '/workspace'),
    hasCapacity: session => storyCapacity(scope.tokenMeter, session),
  }) });
}
