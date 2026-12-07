const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const vm = require('node:vm');
const { applyMerge } = require('./merge-native-ru-022.cjs');
const { dictionaries } = require('./extract-locales.cjs');

function fixture(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'merge-ru-'));
  t.after(() => fs.rmSync(dir, {recursive:true, force:true}));
  const modules = path.join(dir, 'node_modules'), ui = path.join(dir, 'ui'), folder = path.join(modules, '@deepseek-ai', 'dsh-client-ui-example');
  fs.mkdirSync(path.join(folder, 'lib'), {recursive:true}); fs.mkdirSync(ui);
  fs.writeFileSync(path.join(folder, 'package.json'), JSON.stringify({version:'0.2.2-rc.1'}));
  const file = path.join(folder, 'lib/client.js');
  const source = `const base={native:'Исходное'}; const en={greeting:'Hello {name}',native:'Native'}; const ru={...base,greeting:'Привет {name}'}; ctx.locale.register('chat',{en,ru});`;
  fs.writeFileSync(file, source);
  const local = path.join(ui, 'ru-test.json');
  fs.writeFileSync(local, JSON.stringify({chat:{greeting:'Здравствуйте {name}',custom:'Своя строка'},gatewayTest:{ok:'Да'}}));
  return {modules,ui,file,local,source};
}
test('merges overrides after native spread, preserves fallback keys and is idempotent', t => {
  const f = fixture(t), result = applyMerge(f.modules, f.ui);
  assert.deepEqual(result, {files:1,namespaces:1,keys:2});
  const merged = fs.readFileSync(f.file, 'utf8');
  assert.deepEqual(dictionaries(merged,'ru').chat, {native:'Исходное',greeting:'Здравствуйте {name}',custom:'Своя строка'});
  assert.deepEqual(applyMerge(f.modules, f.ui), {files:0,namespaces:1,keys:2});
  assert.equal(fs.readFileSync(f.file, 'utf8'), merged);
  assert.ok(fs.existsSync(path.join(f.ui, '.native-ru-022-proof.json')));
});
test('fails before writes for mismatched placeholders, unknown namespaces and ambiguous bindings', t => {
  const f = fixture(t);
  for (const value of [{chat:{greeting:'Нет {wrong}'}}, {unknown:{x:'x'}}]) {
    fs.writeFileSync(f.local, JSON.stringify(value));
    assert.throws(() => applyMerge(f.modules, f.ui));
    assert.equal(fs.readFileSync(f.file,'utf8'), f.source);
    assert.equal(fs.existsSync(path.join(f.ui,'.native-ru-022-proof.json')), false);
  }
  fs.writeFileSync(f.local, JSON.stringify({chat:{greeting:'Привет {name}'}}));
  fs.writeFileSync(f.file, f.source + '\nfunction other(){const ru={};}');
  assert.throws(() => applyMerge(f.modules, f.ui), /Ambiguous binding/);
});
test('native locale change reads merged RU and leaves English and fallback intact', t => {
  const installed = process.env.HARNESS_022_DEEPSEEK_ROOT;
  if (!installed) return t.skip('requires rc.1 locale runtime');
  const f = fixture(t); applyMerge(f.modules, f.ui);
  const merged = fs.readFileSync(f.file,'utf8'), en = dictionaries(merged,'en').chat, ru = dictionaries(merged,'ru').chat;
  const source = fs.readFileSync(path.join(installed,'dsh-client-locale/lib/client.js'),'utf8');
  const start = source.indexOf('var LocaleRuntime = class {'), end = source.indexOf('\n\t\t/**', start);
  assert.ok(start >= 0 && end > start);
  const Runtime = vm.runInNewContext(`${source.slice(start,end)}; LocaleRuntime`, {
    BUILT_IN_LOCALES:[{id:'en',label:'English'},{id:'ru',label:'Русский',fallback:'en'}],
    localeKey:value=>value.toLowerCase(), resolveInitialLocale:()=> 'en', LOCALE_ID_PATTERN:/^[a-zA-Z-]+$/, console,
  });
  const events = [], runtime = new Runtime({emit:(...event)=>events.push(event)}, undefined, undefined);
  runtime.register('chat',{en,ru}); const translate = runtime.bind('chat');
  assert.equal(translate('greeting',{name:'Test'}),'Hello Test');
  runtime.setLocale('ru');
  assert.equal(translate('greeting',{name:'Тест'}),'Здравствуйте Тест');
  assert.equal(translate('native'),'Исходное');
  assert.equal(translate('custom'),'Своя строка');
  runtime.setLocale('en');
  assert.equal(translate('greeting',{name:'Test'}),'Hello Test');
  assert.equal(events.filter(([name])=>name === 'locale/change').length, 2);
});
