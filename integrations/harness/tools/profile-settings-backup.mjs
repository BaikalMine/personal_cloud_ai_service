import { readFile,readdir,writeFile,lstat,chown,chmod } from 'node:fs/promises';
import { join } from 'node:path';
const [mode,kind]=process.argv.slice(2);
if(!['snapshot','restore'].includes(mode)||!['admin','users'].includes(kind))throw Error('Invalid backup mode');
const backup=`/backup/${kind}-settings.json`;
if(mode==='snapshot'){
 const profiles=kind==='admin'?['dsh/profiles/web']:(await readdir('/source/users')).filter(x=>/^u[1-9]\d*$/.test(x)).map(x=>`users/${x}/dsh/profiles/web`);
 const rows=[];
 for(const profile of profiles)for(const name of ['package.json','cordis.patch.yml']){
  const relative=`${profile}/${name}`,path=join('/source',relative);
  try{const info=await lstat(path);if(!info.isFile()||info.isSymbolicLink())throw Error('Profile settings must be regular files');rows.push({relative,contents:await readFile(path,'utf8'),uid:info.uid,gid:info.gid,mode:info.mode&0o777});}
  catch(e){if(e.code!=='ENOENT')throw e}
 }
 await writeFile(backup,JSON.stringify(rows),{mode:0o600,flag:'wx'});
 console.log(`Saved ${rows.length} private ${kind} settings files`);
}else{
 const rows=JSON.parse(await readFile(backup,'utf8'));
 for(const row of rows){
  const prefix=kind==='admin'?/^dsh\/profiles\/web\/(package\.json|cordis\.patch\.yml)$/:/^users\/u[1-9]\d*\/dsh\/profiles\/web\/(package\.json|cordis\.patch\.yml)$/;
  if(!prefix.test(row.relative))throw Error('Invalid backup file path');
  const path=join('/source',row.relative),info=await lstat(path);
  if(!info.isFile()||info.isSymbolicLink())throw Error('Profile settings changed type');
  await writeFile(path,row.contents);await chmod(path,row.mode);await chown(path,row.uid,row.gid);
 }
 console.log(`Restored ${rows.length} ${kind} settings files; history and memory preserved`);
}
