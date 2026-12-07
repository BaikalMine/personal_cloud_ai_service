import { readFile, readdir, writeFile, lstat, readlink, unlink, chown, chmod } from 'node:fs/promises';
import { join } from 'node:path';
const [mode,kind]=process.argv.slice(2);
if(!['snapshot','restore'].includes(mode)||!['admin','users'].includes(kind))throw Error('Invalid backup mode');
const snapshot=`/backup/${kind}-profiles.json`;
if(mode==='snapshot'){
 const profiles=kind==='admin'?['dsh/profiles/web']:(await readdir('/source/users')).filter(x=>/^u[1-9]\d*$/.test(x)).map(x=>`users/${x}/dsh/profiles/web`);
 const rows=[];
 for(const profile of profiles){
  const path=join('/source',profile,'package.json');
  try{const info=await lstat(path);if(!info.isFile()||info.isSymbolicLink())throw Error('Profile manifest is not regular');rows.push({profile,contents:await readFile(path,'utf8'),uid:info.uid,gid:info.gid,mode:info.mode&0o777});}
  catch(e){if(e.code!=='ENOENT')throw e}
 }
 await writeFile(snapshot,JSON.stringify(rows),{mode:0o600,flag:'wx'});
 console.log(`Backed up ${rows.length} ${kind} profiles`);
}else{
 const rows=JSON.parse(await readFile(snapshot,'utf8'));
 for(const row of rows){
  if(!(kind==='admin'?row.profile==='dsh/profiles/web':/^users\/u[1-9]\d*\/dsh\/profiles\/web$/.test(row.profile)))throw Error('Invalid profile backup path');
  const root=join('/source',row.profile),manifest=join(root,'package.json');
  if((await lstat(manifest)).isSymbolicLink())throw Error('Profile manifest changed into symlink');
  await writeFile(manifest,row.contents);await chmod(manifest,row.mode);await chown(manifest,row.uid,row.gid);
  const link=join(root,'node_modules/dsh-mnemon');
  try{if((await lstat(link)).isSymbolicLink()&&await readlink(link)==='/opt/mnemon-plugins/node_modules/dsh-mnemon')await unlink(link);}catch(e){if(e.code!=='ENOENT')throw e}
 }
 console.log(`Restored ${rows.length} ${kind} profiles; memory files preserved`);
}
