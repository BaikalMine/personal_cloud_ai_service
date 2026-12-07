# Disable only the automatic Mnemon snapshot

This is a build-time change to the installed Mnemon 0.5.40 bundle on DSH
0.2.2-rc.4. The patch checks the input SHA-256 and changes only the automatic
snapshot call in the first-step hook. It does not disable the plugin, tool
registration, UI, reminders, manual retrieval, storage or writeback. Previously
recorded context in session history and compaction summaries is not removed.

## Reproduce the A/B smoke (PowerShell, from gateway-src)

```powershell
$base = 'ai-gateway-harness:krea-native-relay-20261118'
if ((docker image inspect $base --format '{{.Id}}') -ne 'sha256:87180b8d976016213ad0263d33779d977f615dd22357789177bf7f503822836c') { throw 'Baseline changed' }
$dir = (Resolve-Path integrations/harness/mnemon-manual).Path
docker build --network none --build-arg "BASE=$base" -t local/harness-mnemon:manual-smoke $dir
if ($LASTEXITCODE) { throw 'Build failed' }
$opts = @('--rm','--network','none','--read-only','--cap-drop=ALL','--security-opt','no-new-privileges','--tmpfs','/tmp:rw,exec,uid=1000,gid=1000','--tmpfs','/data:rw,uid=1000,gid=1000','--tmpfs','/workspace:rw,uid=1000,gid=1000','--mount',"type=bind,source=$dir/smoke.mjs,target=/fixture.mjs,readonly",'--entrypoint','node')
docker run @opts $base /fixture.mjs baseline
if ($LASTEXITCODE) { throw 'Positive control failed' }
docker run @opts local/harness-mnemon:manual-smoke /fixture.mjs manual
if ($LASTEXITCODE) { throw 'Manual-only test failed' }
```

The test boots the original entrypoint on private loopback with empty tmpfs
storage and an SSE model fixture. It verifies authenticated UI RPC write/read,
checks the marker in actual model requests for two new sessions, then asks the
model fixture to call the real runtime-memory tool and verifies the separate
tool-written value via the UI RPC. It is not a browser screenshot test.

## One combined release overlay

Use the same verified base for the donor and the final image. In the existing
assembly stage, copy the verified file from the donor into the payload, beside
the other agent's reviewed files:

```dockerfile
# In the payload assembly stage, before the final FROM:
COPY --from=local/harness-mnemon:manual-smoke --chmod=0644 /opt/mnemon-plugins/node_modules/dsh-mnemon/lib/index.js /payload/opt/mnemon-plugins/node_modules/dsh-mnemon/lib/index.js
# Final stage: FROM the verified original base, then one COPY:
# COPY --from=assembly /payload/ /
```

Pin or verify the donor ID before use. Do not copy a profile, a node_modules tree,
a data directory or the test script. Run the manual-mode smoke on the combined
image as well; a later overlay can accidentally put the original bundle back.
