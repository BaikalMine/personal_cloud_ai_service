const fs = require('node:fs/promises');
const path = require('node:path');
const {createHash} = require('node:crypto');

const sections = [
  ['Референсы', [['3538','Баланс референсов'],['3513','Identity Edit'],['3539','Grounded Encode'],['3680','Убрать фон · Фото 1'],['3681','Убрать фон · Фото 2'],['3682','Убрать фон · Фото 3'],['3683','Убрать фон · Фото 4'],['3518','Кодирование глубины']]],
  ['Семплирование', [['2719','Moodboard'],['1292','Сдвиг модели'],['3927','Кривая сигм'],['3907','Detail Daemon'],['3014','Детализация после генерации']]],
  ['Детализация', [['4014','Глаза'],['4013','Лицо'],['4015','Руки'],['4019','Размер области'],['4017','Описание глаз'],['4016','Описание лица'],['4018','Описание рук'],['4046','VOSR2']]],
  ['Кожа', [['3659','Удаление шума'],['3662','Маска человека'],['3657','Восстановление текстуры'],['3658','Тон кожи'],['3839','Текстура кожи'],['3995','Естественный вид']]],
  ['Свет и глубина', [['3698','Освещение'],['3800','Глубина резкости'],['3801','Световой ореол'],['3634','Свечение']]],
  ['Цвет и оптика', [['3645','Чёткость'],['3643','Насыщенность'],['3642','Тени и свет'],['3641','Баланс белого'],['3646','Перенос цвета'],['3631','Цветная плёнка'],['3632','Чёрно-белая плёнка'],['3636','Объектив'],['3624','LUT'],['3629','Зерно'],['3773','Камера телефона'],['3774','Размытие движения'],['3832','Виньетка']]],
  ['Кадр и подпись', [['3623','Кадрирование'],['3622','Подпись'],['3621','Водяной знак · Фото 4'],['3870','Расширение кадра'],['3878','AnyPaint'],['3517','Depth ControlNet']]],
];
const toggleIDs = new Set(['4014','4013','4015','4046','3659','3657','3658','3839','3995','3698','3800','3801','3634','3645','3643','3642','3641','3646','3631','3632','3636','3624','3629','3773','3774','3832','3623','3622','3621']);
for(const id of ['3680','3681','3682','3683'])toggleIDs.add(id);
const blocked = new Set(['block','keep_frame','model','model_file','text_encoder','vae','sam3_model','segformer_model','vitmatte_model','lora','lora_name','device','image','mask','pipe','seed','seed_value','upscale_by','filename','path','model_name','filename_prefix','rows','points','sampler_name','scheduler','total_steps','step_swap','cfg_1','cfg_2','denoise','_gap1','_gap2','value','min','max','step','decimals','reset curve','save curve','lora_rows','folder','list_file']);
const labels = {strength:'Сила',amount:'Интенсивность',threshold:'Порог',grow:'Расширение маски',feather:'Растушёвка',padding:'Отступ',blend:'Смешивание',cfg:'CFG',tone_match:'Согласовать цвет',prompt:'Область',positive:'Описание',preset:'Профиль',resolution:'Разрешение',tile_size:'Размер плитки',vae_tile_size:'Плитка VAE',color_alignment:'Согласование цвета',left:'Слева',right:'Справа',top:'Сверху',bottom:'Снизу',fill:'Заполнение',text:'Текст',font_size:'Размер шрифта',detailer_steps:'Шаги детализации',crop_to_mask:'Обрезать по маске',vlm_reference:'Сохранить привязку к фото',lora_strength:'Сила адаптера',width:'Ширина',height:'Высота'};

(async () => {
  const v29=process.argv.includes('--v29');
  const root = path.resolve(__dirname,'..'), stage = path.join(root,v29?'artifacts/krea2-v29-20261110':'artifacts/krea2-full-20261013');
  if(v29){
    sections[1][1]=sections[1][1].map(([id,label])=>[id==='1292'?'4102':id,label]);
    sections[2][1].push(['4150','RelayVSR']);
    sections[3][1]=[['3659','Удаление шума'],['3662','Маска человека'],['4096','Skin Master'],['3995','Естественный вид']];
    sections[6][1].push(['4089','Маска редактирования']);
    toggleIDs.add('4096');toggleIDs.add('4150');
  }
  const schemaArgument=process.argv.indexOf('--schema-url');
  const schemaURL=schemaArgument>=0?process.argv[schemaArgument+1]:'http://127.0.0.1:18188/object_info';
  if(!['http://127.0.0.1:18188/object_info','http://127.0.0.1:8188/object_info'].includes(schemaURL))throw new Error('Only a local Comfy schema is supported');
  const response = await fetch(schemaURL);
  if(!response.ok) throw new Error('Staging schema unavailable');
  const schemas = await response.json();
  const folder = path.join(root,'internal/gateway/krea_pro_graphs');
  await fs.mkdir(folder,{recursive:true});
  const modes = ['text','reference','identity','references','control','inpaint','outpaint','lighting','detailers','references-2','references-3','identity-2','identity-3','identity-4','control-2','control-3','control-4'];
  const graphs = {}, union = {};
  for(const mode of modes){
    const graph = JSON.parse(await fs.readFile(path.join(stage,`full-${mode}.api.json`)));
    graphs[mode] = graph;
    Object.assign(union,graph);
    await fs.writeFile(path.join(folder,`${mode}.json`),JSON.stringify(graph,null,2));
  }
  const options = [];
  for(const [section, entries] of sections) for(const [id,label] of entries){
    const node = union[id];
    if(!node) throw new Error(`Missing full graph control ${id}`);
    const schema = schemas[node.class_type];
    const fields = {...schema.input.required,...schema.input.optional};
    const inputs = [];
    for(const [name,spec] of Object.entries(fields)){
      if(name==='metadata_json')continue;
      if((blocked.has(name) && !(name==='denoise' && id!=='3014') && !(name==='value' && id==='4019')) || name.startsWith('_')) continue;
      const [type, meta = {}] = spec;
      const value = node.inputs[name];
      let resolved;
      if(Array.isArray(value)) {
        const producer=union[value[0]];
        if(producer?.class_type==='LCControlPanel') resolved=JSON.parse(producer.inputs.rows)[value[1]]?.value;
        if(producer?.class_type==='LCSlider') resolved=producer.inputs.value;
        if(producer?.class_type==='mxSlider') resolved=producer.inputs.isfloatX?producer.inputs.Xf:producer.inputs.Xi;
      }
      if(Array.isArray(value) && typeof value[0]==='string' && Number.isInteger(value[1])) {
        if(!['feather','denoise','inpaint_resolution','ref_boost','ref_boost_a'].includes(name)) continue;
      }
      if(!Array.isArray(type) && !['INT','FLOAT','BOOLEAN','STRING'].includes(type)) continue;
      if(Array.isArray(type) && type.some(v=>typeof v!=='string' && typeof v!=='number')) continue;
      if(name.includes('model') || name.includes('path') || name.includes('file')) continue;
      inputs.push({name,label:labels[name]||name.replaceAll('_',' '),type:Array.isArray(type)?'COMBO':type,
        choices:Array.isArray(type)?type:undefined,min:meta.min,max:meta.max,step:meta.step,
        default:Array.isArray(value)?(resolved??meta.default):(value ?? meta.default ?? (type==='BOOLEAN'?false:type==='STRING'?'':0))});
      if(id==='4019' && name==='value') Object.assign(inputs[inputs.length-1],{label:'Разрешение',min:node.inputs.min,max:node.inputs.max,step:node.inputs.step});
    }
    options.push({id,label,section,toggle:toggleIDs.has(id),enabled:id==='4046',fields:inputs});
  }
  await fs.writeFile(path.join(folder,'options.json'),JSON.stringify(options,null,2));
  if(v29)await fs.writeFile(path.join(folder,'workflow-version.json'),JSON.stringify({version:'29.0.1',source_nodes:334,sha256:'67b3073bbb07d679d9da9002bc6d5cbaffeab13fc1b433feacb15a2e1ab8589c'}));
  await fs.writeFile(path.join(root,'internal/gateway/static/krea-pro-options.json'),JSON.stringify(options));
  const classes = [...new Set(Object.values(union).map(n=>n.class_type).concat(['GatewayKreaProBypass','ImageToMask','ImageScale','LoraLoader']))].sort();
  for (const name of classes) if(!schemas[name]) throw new Error(`Missing runtime class ${name}`);
  await fs.writeFile(path.join(folder,'classes.json'),JSON.stringify(classes,null,2));
  const subset=Object.fromEntries(classes.map(name=>[name,schemas[name]]));
  await fs.writeFile(path.join(root,'internal/gateway/testdata/object_info/krea2-pro.json'),JSON.stringify({schema_version:1,family:'krea2-pro',captured_at:new Date().toISOString(),source_fingerprint:createHash('sha256').update(JSON.stringify(subset)).digest('hex'),nodes:subset}));
  console.log(JSON.stringify({modes:modes.length,controls:options.length,parameters:options.reduce((n,x)=>n+x.fields.length,0),classes:classes.length}));
})().catch(error=>{console.error(error);process.exitCode=1;});
