# Krea2 Turbo finalist smoke

This is an opt-in operator test, not a training job or an automatic promotion.
Use only synthetic adapters; it neither reads the training library nor installs
private training checkpoints. Do not substitute real adapters for the fixtures.

The two deterministic rank-one safetensors target the Krea2 block 0 attention
output projection. The script checks the installed Turbo tensor shape before
registering those exact files with the local model manager. No CivitAI IDs are
invented. Unknown adapters must fail preflight. The temporary entries can be
visible in the shared executor catalog until removal.

From the repository root on the Windows executor:

```powershell
$run = [guid]::NewGuid().ToString()
$client = 'scripts/smoke-lora-turbo-finalists.py'
$root = 'C:/Work/ComfyUI/models/loras/Krea2'
python $client make $run $root
python $client register $run $root
Get-Content -Raw $client | docker exec -i ai-gateway-harness-ultra /usr/bin/python3 - compare $run
# After every submitted test job has settled:
python $client unregister $run $root
```

The runner uses the scoped local service API and the website preset; admission,
mining coordination and settlement are handled by Gateway. It does not POST
directly to ComfyUI's prompt queue. Each scene uses the same prompt, seed,
dimensions and native Turbo graph for the control and both variants. The only
generation difference is the model adapter (model strength 1, CLIP strength 0).
The two prompts contain no human subjects. Different outputs show that the
execution path responds to the weights, not that one character LoRA is better.

Keep the printed job IDs. If polling times out, inspect or cancel only those
jobs and wait for settlement before removing the fixtures. Do not reset the GPU
or restart a service to clear the queue. The six output PNGs are available from
the scoped jobs endpoint after GPU release.

The website and broker have separate graph builders. Export the Go fixtures
with `KREA_PARITY_FIXTURE` set and `go test -count=1 -run ^TestExportKreaParityFixtures$ ./internal/gateway`,
then run `python integrations/harness-ultra/check_modes_parity.py <fixture.json>`.
It compares all reachable nodes including the selected adapters and ignores
only non-rendering metadata and the final output namespace.
