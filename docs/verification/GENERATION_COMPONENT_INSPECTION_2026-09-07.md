# F09 Generation Component File Inspection

Date: 2026-09-07. Implemented and verified locally; not deployed.
This is the host-file observation increment, not completion of F09 or D05.

## Runtime Contract

The existing authenticated Windows training agent exposes
`POST /v1/generation/components/inspect`. It accepts only a versioned request ID
and up to 64 unique kind/relative-name references. It does not accept file roots,
arbitrary graph code, launch parameters, or absolute paths. Unknown fields,
trailing JSON, query parameters and requests exceeding 128 KiB are rejected.
It shares the existing private agent credential; this is not a public endpoint.

`componentinspection` opens only operator-configured per-kind roots with
`os.OpenRoot`. Files must be regular, within the roots and at most 64 GiB.
Multiple matching roots are ambiguous. An inaccessible configured root prevents
selection even when a different root contains the name. No sibling directory
is inferred from the LoRA training configuration. Root paths never enter the
response, passport or Gateway configuration.

One background worker streams SHA-256 without loading model contents into RAM.
The queue is bounded to 64 and the in-memory cache to 256 entries. HTTP requests
schedule work and return pending; they do not wait for the full file hash.
Each hash checks cancellation and has a ten-minute deadline. File identity,
size and modification time are checked before/after reading and after resolving
the configured roots again. Errors never carry a successful hash.

Successful digests expire after ten minutes; transient hash errors after five
seconds. Every cache lookup reopens and checks file identity/size/mtime. Restart
discards the cache and hashes again. `hashed_at` is the byte-reading time;
`checked_at` is the metadata recheck time; `cached=true` means digest reuse.
The client rejects observations older than one minute and hashes more than
eleven minutes older than the check, as well as future, mismatched, oversized,
truncated or trailing responses. Redirects are not followed.

With `GENERATION_COMPONENT_INSPECTION_ENABLED=true`, the shared generation
dispatcher inspects before GPU admission and mining pause. Pending, busy, old
agent, transport failure, unavailable and unstable observations postpone the
same durable job with its existing quota reservation. Missing, ambiguous,
unconfigured and oversized files fail explicitly and use existing cleanup.
Verified observations bind to the exact job/reference digest and are saved in
the existing encrypted execution snapshot. No additional migration is needed.
The final submission fence still prevents a cancelled or stale claim from
sending. Ordinary, batch and LoRA comparison dispatch share this path.

The flag defaults to false for coordinated rollout. Disabled inspection keeps
the previous dispatch behavior and the explicit missing-file-hash evidence gap.
No synthetic hashes are assigned to older or uninspected jobs.

## Rollout Runbook

1. Keep the Gateway flag false. Deploy the tested agent only in an approved
   maintenance window; do not interrupt an active training job. No ComfyUI
   restart, Python environment change or custom node is required.
2. Add `generation_component_directories` to the agent JSON. Keys are
   `checkpoint`, `diffusion_model`, `text_encoder`, `vae`, `lora`, `upscale_model`,
   `interpolation_model`, `lut`, or `model`. Values are arrays of 1-8 clean
   absolute host paths, matching the operator's actual ComfyUI model roots.
   Map custom-node roots explicitly. Example fragment only:

   ```json
   {
     "generation_component_directories": {
       "diffusion_model": ["C:\\Work\\ComfyUI\\models\\diffusion_models"],
       "text_encoder": ["C:\\Work\\ComfyUI\\models\\text_encoders"],
       "vae": ["C:\\Work\\ComfyUI\\models\\vae"],
       "lora": ["C:\\Work\\ComfyUI\\models\\loras"]
     }
   }
   ```

3. Verify the authenticated endpoint using known installed relative names.
   A first pending response is expected. Check complete hashes against local
   files, then removal/replacement in an isolated fixture root. Do not add
   private directories merely to make an unknown loader reference pass.
4. Enable the Gateway flag only after every supported generation profile's
   component categories have correct mappings. Roll out Gateway without
   restarting ComfyUI. Confirm a controlled job waits without GPU admission,
   then records the expected observations before a single submission.
5. If inspection is unavailable, preserve waiting jobs and diagnose the agent,
   root permissions and mappings. Disabling the flag deliberately allows jobs
   without file-hash evidence; treat this as an explicit operator decision,
   not an automatic fallback. Preserve already-recorded execution snapshots.

## Evidence Limits

The source label is `configured_generation_directories`, not a claim that these
are ComfyUI's runtime-loaded bytes. A misconfigured operator mapping may point
to a different installed copy. ComfyUI may retain older tensors in memory; a
file may change after observation and before load. Metadata-preserving in-place
writes are not detected until digest expiry/restart. There is no file lock or
runtime attestation, and no bit-identical-output guarantee. Keep model roots
operator-controlled; this is not protection against a malicious host operator.

Referenced loader nodes may not all execute. Source media byte identity,
measured output dimensions/FPS, saved-versus-current repeat compatibility,
separate postprocessing jobs/quotas and the D05 inspector UI remain open.
No frontend was changed, so this increment makes no new browser/visual claim.

## Verification

- Full uncached Go suite with isolated PostgreSQL passed:
  `go test -p 1 -count=1 ./...`.
- `go vet ./...` passed. Scoped `gofmt -l` produced no filenames; no unrelated
  CRLF rewrite was performed.
- Race detector passed for componentinspection, loratraining, trainingagent,
  config and gateway with the Component/Inspector/GenerationExecution/
  GenerationPassport/GenerationDispatch test selection.
- The final, strengthened Gateway integration test also passed separately under
  race detection with the actual database-backed GPU coordinator enabled.
- Windows amd64 training-agent cross-build passed. The cross-compiled inspector
  test binary was executed on this Windows host: four top-level tests passed;
  the symlink test was skipped because the process lacks symlink privilege.
  Linux symlink escape checks passed. No Windows symlink acceptance is claimed.

`componentinspection/inspector_test.go` covers real byte digests, stable cache
reuse, same-size/mtime replacement, in-place changes, deletion, multiple roots,
out-of-root links, nonregular files, mutation during reading, cancellation,
concurrent requests and restart rehashing. Client tests reject wrong IDs,
request digests, file names, counts, states, hashes, sizes and observation times;
they also cover unavailable endpoints, forbidden redirects and malformed bodies.

Agent tests use its actual authenticated HTTP handler and a real temporary
file, including post-hash removal and a closed inspector, without creating any
training job. Gateway tests cover the disabled flag, old/unconfigured agents,
pending/error states, deduplicated normalized names, encrypted hash capture,
retained runtime-attestation gap and rejection of a changed graph's observation.

The PostgreSQL dispatch fixture schedules the real filesystem inspector and
holds only the HTTP observation response to make pending deterministic. It
checks no GPU/mining record or activity probe, no Comfy POST or execution record,
and preservation of uncommitted quota while waiting. Replacement records hashes
of the new bytes and sends once with its own GPU work. Missing files fail with
quota/resources released; cancelled waiting jobs are not sent. Existing
submission-fence, lost-response and passport-ownership regressions also passed.

All tests use temporary files, fake ComfyUI HTTP and a separate tmpfs PostgreSQL
with no published ports. The temporary `gateway-components-db-20260907` container,
`gateway-components-test-net-20260907` network and native test executable were
removed. The pre-existing module cache and previews were retained. No production,
ComfyUI, real GPU or mining process was modified or exercised.
