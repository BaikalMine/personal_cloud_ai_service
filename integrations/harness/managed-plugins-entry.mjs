import { installManagedPlugins } from './managed-plugins.mjs';
await installManagedPlugins(`${process.env.DSH_HOME}/profiles/web`, '/opt/managed-harness-plugins/node_modules');
await import('./entry.mjs');
