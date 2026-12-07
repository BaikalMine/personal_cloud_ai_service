import { prepareMnemon } from './mnemon-policy.mjs';
import { installManagedPlugins } from './managed-plugins.mjs';
await installManagedPlugins(`${process.env.DSH_HOME}/profiles/web`, '/opt/managed-harness-plugins/node_modules');
await prepareMnemon(process.env.DSH_HOME);
await import(process.env.HARNESS_USER_MODE === 'true' ? './users-base-entry.mjs' : './managed-plugins-entry.mjs');
