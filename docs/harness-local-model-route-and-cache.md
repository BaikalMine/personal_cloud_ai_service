# Harness local-model route and cache

- Gateway's `HARNESS_MODEL_UPSTREAM` must resolve to the verified Docker-to-host
  bridge (`http://host.docker.internal:8197` on this installation).
  Compose interpolates `${HARNESS_NATIVE_API_URL}` before starting containers;
  adding a variable to a service's `environment:` does not override interpolation.
  Verify the resolved value and an authenticated `GET /v1/models` from the
  Gateway network before restarting Gateway. This does not allocate the GPU.
- Unreachable upstream: `/internal/harness/harness/task` can return 503 after
  30 seconds. An alive Harness HTTP endpoint or the inference worker's separate
  health port is not evidence that the Harness model/admission route works.
- The native Windows worker holds file-backed mappings for Ollama weights. It
  does not keep a WSL copy of the model. An `expired` event releases the worker's
  mapping after 15 unused minutes; Windows may retain reclaimable standby pages.
  `renewed` says the mapping was reused, not how many physical disk reads occurred.
- On 2026-11-18, normal operation showed load to 19,851 MiB VRAM in 8.95 s
  and 1.4 MiB total physical disk reads during the bounded load observation.
  The counter includes all physical disks and unrelated I/O; this is an upper
  bound, not a file attribution. The last eight observed expirations occurred
  900 s after the last successful use.

`scripts/observe-harness-warm-load.ps1` passively measures a new load from the
last idle sample. It only queries RAM/VRAM attributes and disk counters. It
does not send a model request or access chat content. A high total is
inconclusive without per-file attribution; a very low total relative to
the weights is evidence against a cold SSD load.
