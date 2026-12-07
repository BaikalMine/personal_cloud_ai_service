"""Controlled synthetic Krea comparison through the production Harness image broker."""
import json
import os
import sys
import time
import urllib.error
import urllib.request
import uuid

BASE = 'http://127.0.0.1:8097'
KEY = os.environ['ULTRA_API_KEY']
TERMINAL = {'completed', 'failed', 'cancelled'}


def call(path, body=None):
    data = None if body is None else json.dumps(body, separators=(',', ':')).encode()
    request = urllib.request.Request(BASE + path, data=data, headers={
        'Authorization': 'Bearer ' + KEY, 'Content-Type': 'application/json'})
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            return json.load(response)
    except urllib.error.HTTPError as error:
        detail = error.read(2048).decode('utf-8', 'replace')
        raise RuntimeError(f'HTTP {error.code}: {detail}') from None


def emit(event, **values):
    print(json.dumps({'event': event, **values}, ensure_ascii=True), flush=True)


catalog = call('/v1/catalog')
models = catalog['models']
if not models:
    raise RuntimeError('No usable Krea2 model')
model = next((m for m in models if 'cyberrealistic' in m['name'].lower()),
             next((m for m in models if 'turbo' in m['name'].lower()), models[0]))
common = {'model': model['name'], 'prompt': 'Photorealistic portrait of an adult woman wearing a green linen shirt, soft natural window light, neutral background, realistic skin texture and detailed hair, 85mm photography.',
          'negative_prompt': 'blur, plastic skin, illustration, cartoon, oversharpening',
          'mode': 'text', 'preset': 'website', 'width': 768, 'height': 1024,
          'seed': 4172061, 'steps': 10, 'step_swap': 6, 'cfg': 2, 'cfg_low': 1,
          'detail': 0.34, 'denoise': 1, 'sampler': 'euler', 'scheduler': 'simple',
          'speed_boost': False, 'loras': [], 'detailer_loras': []}
for scale in (1, 2):
    plan = call('/v1/plan', {**common, 'upscale': scale})
    if plan.get('executor_validated') is not True:
        raise RuntimeError('Preflight was not confirmed')
    emit('preflight', scale=scale, validated=True)
emit('configuration', model=model['name'], width=768, height=1024, seed=common['seed'], steps=10, cfg=2)
if '--preflight' in sys.argv:
    sys.exit(0)

for scale in (1, 2):
    job = str(uuid.uuid4())
    started = time.monotonic()
    emit('submit', scale=scale, id=job)
    # Persist the job identity before submitting. An uncertain POST is never replayed.
    try:
        status = call('/v1/jobs', {'id': job, 'request': {**common, 'upscale': scale}})
    except Exception:
        emit('submission_uncertain', scale=scale, id=job)
        raise
    deadline = time.monotonic() + 2400
    last = None
    while status['state'] not in TERMINAL:
        state = (status['state'], status.get('stage'))
        if state != last:
            emit('state', scale=scale, id=job, state=state[0], stage=state[1])
            last = state
        if time.monotonic() >= deadline:
            emit('timeout_cancel_requested', scale=scale, id=job)
            call('/v1/jobs/' + job + '/cancel', {})
            raise RuntimeError('Timed out; cancellation requested, verify GPU settlement before any recovery')
        time.sleep(10)
        status = call('/v1/jobs/' + job)
    if status['state'] != 'completed' or not status.get('outputs'):
        emit('failed', scale=scale, id=job, state=status['state'], detail=status.get('error', '')[:600])
        raise RuntimeError('Benchmark did not complete')
    emit('completed', scale=scale, id=job, wall_seconds=round(time.monotonic()-started, 1),
         elapsed_seconds=status['elapsed_seconds'], outputs=status['outputs'])
