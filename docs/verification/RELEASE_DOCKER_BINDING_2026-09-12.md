# F14 Docker Runtime Binding - 2026-09-12

Status: implemented local Docker/Gateway/database observation. This is not the
managed installer, operation journal, workload fence or release drill. F14 and
the overall product/redesign plan remain open. Production was not changed.

## Runtime Boundary

`release.ObserveDockerGateway` and `release-tool --mode docker-binding` combine
the verified installed package with an explicitly selected local Linux/amd64
Engine, full container ID, running Gateway process, actual executable, published
port and real database challenge. A tag, container name, build report or separate
database snapshot cannot stand in for the combined observation.

The Engine client supports explicit Unix sockets and native Windows named pipes.
It ignores Docker context/environment settings, has no proxy or redirect support,
uses fixed GET routes in API v1.47, and bounds time, headers and JSON/archive data.
Windows pipe IO uses the pinned Microsoft `go-winio` v0.6.2 dependency. This is
native pipe transport, not shell execution of a Docker CLI inside production.

Checks cover exact image/container IDs, stable container start/PID/restart count,
direct `/app/gateway` startup, working directory and arguments, read-only root,
privileged/shared-namespace refusal, protected-path mounts, published origin
mapping, daemon process listing and streamed executable hash. Docker init is
supported as the sole direct parent of the selected Gateway process. Extra
health/media child processes are not mistaken for that process.

The binary is read through the Engine archive endpoint, without extraction or
execution. Exactly one regular `gateway` file and matching path-stat/size/hash
are required; symlinks, unexpected archive entries and mismatched bytes fail.
The normal admin cookie is sent only after those host checks pass. The database
challenge then verifies the Gateway store's current database and live coordinator
session. Repeat process, lifetime, complete private configuration/mount/network
fingerprint and Engine-ID observations enclose the proof.

The public report includes only validated identity/build fields, timestamps,
stable failure codes and `deployment_authorized=false`. Raw configuration,
environment, mount sources, fingerprints, Engine errors, cookies and URLs are
not published. PIDs refer to the Linux Engine namespace, not the Windows host.

No release/workload/schema mutation is performed by this command. The DB probe
uses temporary session locks; existing normal authentication can refresh session
activity. No Docker create/start/stop/restart/load/exec request is available in
the observer. Mutating Docker commands below belong only to the isolated test
fixture, never to the runtime observer or an administrative installation path.

## Local Evidence

Initial targeted test command with real isolated PostgreSQL:

```text
go test -count=1 -timeout=180s -run 'DockerGateway|RuntimeBinding' -v ./internal/release
```

Passed in 11.530s. Docker Engine replies were modelled for refusal injection;
the database and the existing normal-Gateway binding regression were real.
Coverage includes image/container/argv/root/mount/namespace/port/state refusals,
malformed/missing/duplicate process identities, executable/stat/archive checks,
Engine/configuration/mount/restart/start-time/process changes, wrong database,
normal-auth refusal and private-report redaction. Separate package/config tests
require rejection before even constructing an Engine connection.

Native Windows gate:

```powershell
./scripts/test-release-runtime.ps1 `
    -DockerEndpoint 'npipe:////./pipe/dockerDesktopLinuxEngine' `
    -BuildImage 'ai-gateway-comfy-storage-tests:20260909'
```

The first complete native run passed in 29.23s on Docker Desktop 4.81.0,
Engine 29.6.1/API 1.55, using the observer's pinned API v1.47. It built a real
stamped Linux Gateway, created/saved a real immutable scratch-based image, ran
real Gateway/PostgreSQL containers, and invoked a native Windows release-tool.
It checked both listeners, direct and Docker-init process forms, ordinary-user
refusal, another container with the same build/DB but another port, writable-root
and binary-overlay refusal, and ignored hostile Docker context/environment
overrides in the real CLI.

The source archive and stamped revision in this fixture are synthetic. The
image/executable/Engine/DB interactions are real, but this is not a production
package build or installed-agent acceptance.

The first fixture attempt used `--internal`; Docker returned an empty published
port list. The second diagnostic attempt confirmed `{"5432/tcp":[]}`. Both
attempts failed closed and cleaned their owned resources. The fixture now uses
a separate random bridge network with explicit `127.0.0.1`-only published ports.
PostgreSQL data is tmpfs; the Gateway root is read-only in positive cases and its
spool is tmpfs. Every upstream points to `127.0.0.1:1` inside the fixture. No
production data directory, installed agent or real GPU endpoint is mounted/used.

The parent PowerShell process assigns a random resource label before starting
the native test, and validates exact immutable IDs and labels during fallback
cleanup. Normal Go cleanup removes only newly created fixture IDs. No broad
Compose restart, Docker prune or production container name is used. Dependency
preparation uses the Go checksum database; fixture builds run without network.

The existing PostgreSQL CI stage includes `DockerGateway`, and `scripts/test.ps1`
also calls the native gate. Hosted CI execution is not claimed. Final regression,
real restart-in-observation, cleanup and formatting results follow.

## Final Verification

- Final native Windows gate: **PASS, 18.75s**. A real restart occurs after reading
  the executable. The fixture pins free loopback ports and waits for the new
  Gateway to become ready before continuing the database proof. The old
  observation must fail specifically with `container_changed`, not merely a
  transient HTTP error. A fresh observation and the native CLI then succeed.
  A real different database in the same PostgreSQL cluster is also refused.
- Full `go test -p 1 -count=1 -timeout=240s ./...` with PostgreSQL: **PASS**.
  Database 52.904s, Gateway 116.835s, release 19.245s, store 41.428s; all remaining
  packages passed or had no test files. The opt-in native Docker test is separate.
- Two-pass race gate: **PASS** using
  `go test -race -p 1 -count=2 -timeout=180s -run 'DockerGateway|RuntimeBinding|ValidationSmoke' ./internal/release ./cmd/release-tool ./internal/gateway ./internal/database`.
  Release 29.350s, CLI 1.027s, Gateway 1.682s, database 2.634s. This covers the
  Linux parent tests; native Windows execution and fixture binaries are not
  claimed to be race-instrumented.
- Full `go vet ./...`, Windows/amd64 `CGO_ENABLED=0 go build ./...`, syntax parsing
  of both PowerShell test scripts, and scoped `gofmt -l`: **PASS**. The final
  change after the full/race runs only tightened the opt-in native test fixture;
  the final native gate recompiles and executes that fixture on Windows.
- Native fixture cleanup: subsequent label-filtered container, network and image
  listings were empty. The separate full-Go PostgreSQL container was inspected
  as network-disabled, without ports/bind mounts and with tmpfs data, then removed
  by exact ID after its tests completed.

No browser/JS/screenshot or real-GPU acceptance was rerun for this backend-only
step. No screenshot baseline, production container or installed agent changed.
The full hosted CI pipeline and complete managed-release/recovery drill remain
unverified; these local results are not deployment approval.

## Remaining Scope

The observer trusts the selected local daemon/host and reviewed package. It is
not cryptographic attestation, an atomic snapshot, persistent exclusive ownership
or permission to act later on a recorded PID/container. A privileged host actor
or hostile runtime can violate these assumptions. Native Windows agents are not
covered by this Docker-specific implementation.

The full coordinator still requires protected host journal/lock, intent and
observation of each effect, revalidation before exact service control, coherent
DB/files/journals backup, verified isolated restore, candidate validation,
activation, post-activation recovery and the complete failure-injection drill.
The legacy git/build updater has not been repurposed as that coordinator.

## Primary References

- [Docker Engine API v1.47 specification](https://raw.githubusercontent.com/moby/moby/v27.5.1/docs/api/v1.47.yaml): versioned inspect, top and archive GET routes; open response schemas.
- [Docker container runtime options](https://docs.docker.com/engine/containers/run/): entrypoint/command, mounts and read-only root behavior.
- [Docker port publishing](https://docs.docker.com/engine/network/port-publishing/): host/container port mapping and explicit localhost publication.
- [Microsoft go-winio](https://github.com/microsoft/go-winio/tree/v0.6.2): native Windows named-pipe transport.
