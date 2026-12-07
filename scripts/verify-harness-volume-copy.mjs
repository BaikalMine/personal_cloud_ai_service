// Both trees are frozen and mounted read-only. Never print paths or data.
import { createHash } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { lstat, readdir, readlink } from 'node:fs/promises';
import { join } from 'node:path';

async function digest(path) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(path)) hash.update(chunk);
  return hash.digest('hex');
}
async function check(a,b) {
  const x = await lstat(a), y = await lstat(b);
  if (x.mode !== y.mode || x.uid !== y.uid || x.gid !== y.gid) throw Error();
  if (x.isDirectory()) {
    const names = (await readdir(a)).sort(), other = (await readdir(b)).sort();
    if (names.length !== other.length) throw Error();
    for (let i=0;i<names.length;i++) {
      if(names[i] !== other[i]) throw Error();
      await check(join(a,names[i]), join(b,names[i]));
    }
  } else if (x.isSymbolicLink()) {
    if (await readlink(a) !== await readlink(b)) throw Error();
  } else if (x.isFile()) {
    if (x.size !== y.size || await digest(a) !== await digest(b)) throw Error();
  } else throw Error();
}
try { await check('/original','/snapshot'); console.log('verified'); }
catch { console.error('Volume copy did not verify.'); process.exitCode=1; }
