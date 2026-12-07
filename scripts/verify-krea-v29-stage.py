"""Validate real service-built V29 graphs on a CPU-only ComfyUI; never submit jobs."""
import json
import sys
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'integrations/harness-ultra'))
from builder import build, normalize

CATALOG = {'capabilities':{'relay_vsr':{'available':True,'ready_scales':[2,4]}},'models':[{'name':'Krea2\\krea2TurboFP8_krea2TURBO.safetensors',
                     'text_encoder':'qwen3vl_4b_bf16.safetensors','vae':'krea2RealVae_v10.safetensors'}], 'loras':[]}
COMMON = {'prompt':'A neutral ceramic vase on an oak table in a bright studio, realistic photography.',
          'negative_prompt':'blurry, watermark, cartoon', 'width':512,'height':512,'seed':42,'preset':'website'}
cases = [(mode, count, upscaler, scale) for mode,count in [('text',0),('references',1),('references',4),('identity',1),('identity',2),('control',1),('inpaint',2),('outpaint',1)]
         for upscaler,scale in [('none',1),('vosr',2),('relay',2),('relay',4)]]
results=[]
for mode,count,upscaler,scale in cases:
    request={**COMMON,'mode':mode,'upscaler':upscaler}
    if upscaler=='relay': request['relay_scale']=scale
    elif upscaler=='vosr': request['upscale']=scale
    uploads=[{'id':f'20000000-0000-4000-8000-{i:012d}','name':'gateway-krea-stage-reference.png','width':512,'height':512} for i in range(count)]
    plan=normalize(request,uploads,CATALOG)
    graph=build(plan,uploads,'10000000-0000-4000-8000-000000000001')
    req=urllib.request.Request('http://127.0.0.1:18188/gateway-krea-stage/validate',
        data=json.dumps({'prompt':graph}).encode(),headers={'Content-Type':'application/json'})
    with urllib.request.urlopen(req,timeout=60) as response: validation=json.load(response)
    result={'mode':mode,'images':count,'upscaler':upscaler,'scale':scale,'nodes':len(graph),
            'valid':validation['valid'],'errors':validation.get('node_errors',{})}
    results.append(result)
    print(json.dumps(result),flush=True)
output=ROOT/'artifacts/krea2-v29-20261110/service-stage-validation.json'
output.write_text(json.dumps(results,indent=2),encoding='utf8')
if not all(row['valid'] for row in results): sys.exit(1)
