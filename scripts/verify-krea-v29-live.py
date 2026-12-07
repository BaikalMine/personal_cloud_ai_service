"""Opt-in real GPU probe using the unchanged service queue and candidate broker."""
import json
import os
import sys
import time
import uuid
from pathlib import Path

sys.path.insert(0, '/app')
from server import Broker, Service, TERMINAL

root = Path('/probe-data')
service = Service(root, Broker('http://krea-v29-test-broker:8099/internal/harness-ultra', os.environ['HARNESS_ULTRA_BROKER_KEY']))
catalog = service.broker.call('/catalog')
print(json.dumps({'version': catalog['version'], 'models': len(catalog['models']), 'capabilities': catalog['capabilities']}), flush=True)
request = {
    'prompt': 'Professional studio photograph of a cobalt blue ceramic vase and a single white flower on an oak table, visible natural ceramic texture, soft daylight, neutral grey background, realistic photography.',
    'negative_prompt': 'cartoon, anime, painting, text, watermark, blurry, plastic texture',
    'model': 'Krea2\\krea2TurboFP8_krea2TURBO.safetensors',
    'text_encoder': 'qwen3vl_4b_bf16.safetensors', 'vae': 'krea2RealVae_v10.safetensors',
    'mode': 'text', 'width': 512, 'height': 512, 'steps': 8, 'seed': 294101,
    'upscaler': os.environ.get('PROBE_UPSCALER', 'none'),
}
if request['upscaler'] == 'relay':
    request['relay_scale'] = int(os.environ.get('PROBE_SCALE', '2'))
elif request['upscaler'] == 'vosr':
    request['upscale'] = 2
if os.environ.get('PROBE_PORTRAIT') == '1':
    request.update(width=768, height=1024, prompt='Natural studio portrait photograph of a 35 year old adult woman wearing a navy blue wool sweater, calm expression, natural visible skin texture, soft window light, realistic individual hair strands, neutral background.', settings={'enabled': {'4013': True, '4014': True, '4096': True}})
    if os.environ.get('PROBE_PORTRAIT_RAW') == '1':
        request['settings'] = {'enabled': {'4013': False, '4014': False, '4096': False}}
    elif os.environ.get('PROBE_PORTRAIT_NO_EYES') == '1':
        request['settings']['enabled']['4014'] = False
if os.environ.get('PROBE_REFERENCE'):
    upload = service.upload(Path(os.environ['PROBE_REFERENCE']).read_bytes())
    request.update(mode='references', images=[upload['id']], prompt='Keep the same ceramic vase and white flower. Change the background to a softly lit dark green studio wall. Realistic product photograph, preserve shape and ceramic texture.')
preflight = service.preview(request)
print(json.dumps({'preflight': preflight['executor_validated'], 'base': preflight['base'], 'output': preflight['expected_output'], 'nodes': preflight['reachable_nodes']}), flush=True)
job_id = str(uuid.uuid4())
print(json.dumps({'submitted': job_id, 'upscaler': request['upscaler']}), flush=True)
service.create({'id': job_id, 'request': request})
deadline = time.monotonic() + 1200
last = None
while time.monotonic() < deadline:
    with service.db() as db:
        row = db.execute('SELECT * FROM jobs WHERE id=?', (job_id,)).fetchone()
    service.sync(row)
    status = service.get(job_id)
    current = (status['state'], status['error'])
    if current != last:
        print(json.dumps({'id': job_id, 'state': status['state'], 'elapsed': status['elapsed_seconds'], 'error': status['error']}), flush=True)
        last = current
    if status['state'] in TERMINAL:
        receipt = {'id': job_id, 'state': status['state'], 'elapsed_seconds': status['elapsed_seconds'], 'parameters': status['parameters'], 'outputs': status['outputs'], 'error': status['error']}
        (root / (job_id + '.json')).write_text(json.dumps(receipt, indent=2))
        print(json.dumps({key: receipt[key] for key in ('id', 'state', 'elapsed_seconds', 'outputs', 'error')}), flush=True)
        if status['state'] != 'completed' or not status['outputs']:
            raise SystemExit(1)
        for output in status['outputs']:
            if any(output.get(key) != preflight['expected_output'][key] for key in ('width', 'height')):
                raise RuntimeError('actual PNG dimensions differ from the approved plan')
        break
    time.sleep(2)
else:
    service.cancel(job_id)
    raise RuntimeError('release probe exceeded its deadline; cancellation requested')
