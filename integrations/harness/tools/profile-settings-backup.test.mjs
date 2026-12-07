import {mkdir,writeFile,readFile,stat} from 'node:fs/promises';
import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import assert from 'node:assert/strict';
const exec=promisify(execFile);
for(const [kind,root] of [['admin','/source/dsh/profiles/web'],['users','/source/users/u101/dsh/profiles/web']]){
 await mkdir(root,{recursive:true});await writeFile(root+'/package.json','{"private":true}',{mode:0o600});await writeFile(root+'/cordis.patch.yml','original settings',{mode:0o600});
 await exec(process.execPath,['/tools/profile-settings-backup.mjs','snapshot',kind]);
 await writeFile(root+'/cordis.patch.yml','changed settings');
 await exec(process.execPath,['/tools/profile-settings-backup.mjs','restore',kind]);
 assert.equal(await readFile(root+'/cordis.patch.yml','utf8'),'original settings');assert.equal((await stat(root+'/cordis.patch.yml')).mode&0o777,0o600);
}
console.log('Profile settings snapshot/restore passed on synthetic files');
