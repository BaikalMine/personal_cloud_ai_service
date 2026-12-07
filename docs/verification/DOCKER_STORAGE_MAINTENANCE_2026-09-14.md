# Docker Storage Maintenance Follow-Up

Current status, 15 September: **physical compaction completed** after actual
Windows UAC approval. The VHDX is 36.63 GiB after service recovery, down from
50.54 GiB. The successful attempt is recorded at the end; earlier cancelled
attempts below remain historical evidence, not the current status.

Date: 2026-09-14. The user explicitly approved stopping Docker/WSL, compacting
Docker storage and restarting the services. Application deployment was not
part of this maintenance. The previous cleanup remains recorded in
`DOCKER_STORAGE_CLEANUP_2026-09-13.md`.

## Completed

- All required Go, database, JavaScript and browser checks finished before
  maintenance. The tmpfs PostgreSQL fixture and the disposable preview were
  stopped after validating their full IDs, labels, commands and storage scope;
  both auto-removed. No test image or volume was created.
- Rechecked all 13 image identities. Retained application images, reusable test
  images and the digest-pinned Node image referenced by the test tooling.
  Repeated unused build-cache cleanup with `until=48h`: Docker reclaimed 0 B.
- Recorded the six production container IDs, images, mounts, restart policies,
  health and start times. Stopped the proxies, Gateway, OpenWebUI, moderator and
  PostgreSQL gracefully, with a 60-second stop allowance. No force removal,
  application-volume deletion or version update was used.
- Revalidated `/mnt/docker-desktop-disk` as `/dev/sdd`, ext4, in Docker WSL.
  `/sbin/fstrim --verbose /mnt/docker-desktop-disk` reported 253,198,336 bytes
  (241.5 MiB). The first unqualified command was absent from the exec PATH and
  had no effect; the absolute-path retry succeeded.
- Stopped Docker Desktop through its CLI and shut down WSL. WSL subsequently
  reported docker-desktop stopped. The CLI status command returned unavailable
  after shutdown, which was not treated as proof of a failed shutdown.

## Compaction Not Completed

Exact file: `C:\Users\AI-SERVER\AppData\Local\Docker\wsl\disk\docker_data.vhdx`.
Before and after the maintenance attempt: **54,268,002,304 bytes**, about
**50.54 GiB**. Physical savings from compaction: **0 bytes**.

The current Windows process is not an administrator. `Get-VHD` was denied by
Hyper-V authorization. A fixed-path helper was prepared with administrator,
dynamic-disk, detached-disk and exclusive-file checks before `Optimize-VHD`.
It was launched through `Start-Process -Verb RunAs -WindowStyle Hidden`.
Windows remained at the UAC consent request; no compaction result was produced.

After several minutes of waiting, the pending attempt was cancelled to avoid
prolonging the service outage. The helper now fails immediately, so delayed
approval cannot compact a live Docker disk. The waiting command terminated.
Exclusive access to the VHDX was confirmed and its unchanged size was measured
before Docker was restarted. No Optimize-VHD success is claimed.

The user's maintenance permission was received; the remaining prerequisite is
actual Windows administrator/UAC confirmation during a new offline attempt.
Do not reuse the cancelled helper without a new, checked maintenance sequence.
TRIM counts are not physical VHDX savings and must not be added to prune totals.

References: [Microsoft Optimize-VHD](https://learn.microsoft.com/en-us/powershell/module/hyper-v/optimize-vhd?view=windowsserver2025-ps)
requires a detached or read-only-attached disk; [Docker Desktop CLI](https://docs.docker.com/desktop/features/desktop-cli/)
provides the normal stop/start operations used here.

## Recovery Verified

Docker Engine 29.6.1 restarted. All six original production containers were
started only after rechecking their full IDs and image identities.

| Service | Original Container ID Prefix | Final State |
| --- | --- | --- |
| Gateway | c72d0a10ae38 | healthy |
| Moderator | 99f9c6573741 | healthy |
| PostgreSQL | 8a2eca953d4d | healthy |
| OpenWebUI | 78bd856eb507 | healthy |
| OpenWebUI proxy | 2e49eb301cb5 | running |
| ComfyUI proxy | 35c8b4e44ba5 | running |

HTTP checks: Gateway login on 8090 and 8091 returned 200; the two protected
proxies on 8088/8089 returned the expected unauthenticated 401. Native ComfyUI
on 8188 returned 200 and retained PID 4152 with its original start time
2026-09-13 18:54:47.8767687 +03:00. Its Windows process was never stopped.

The one disposable UI preview was recreated from the same cached image and
read-only source, with the same named caches and loopback port 18095. Its new
ID is `6430cc52e23794bb18d5746f6410ed5b6f713526ddf980870f7c2ffd397dfe18`;
the mining page returned 200. Two old previews from another workspace remain
stopped and untouched. All required command sessions have terminated.

Final Docker inventory: 13 images (15.47 GB), 9 containers (7 running,
769.3 MB), 8 volumes (11.65 GB), 104 build-cache records (8.092 GB).
These categories share layers and are not additive physical disk measurements.

## Second Attempt After Renewed Permission

At approximately 18:29-18:35 Moscow time on 14 September, the user renewed
permission to continue. A new one-shot elevated helper requested Windows UAC
before any service shutdown. It required administrator readiness, a short-lived
offline request, a fixed VHDX path, a dynamic detached disk and exclusive file
access. The offline request was never issued.

Windows remained at the consent request for more than five minutes. No ready
file or compaction result was produced. The attempt was cancelled; a persistent
cancellation marker and an immediate script failure prevent late approval from
starting maintenance. Docker, WSL and all application services stayed running
throughout this attempt. Optimize-VHD did not run.

All 13 existing image identities were rechecked. No newly redundant images
were identified; application and reusable test images were retained. Unused
build-cache pruning with `until=48h` again reclaimed 0 B. No application volumes
or containers were removed. The VHDX still measured 54,268,002,304 bytes.

HTTP checks again returned 200 for Gateway login on 8090/8091, native ComfyUI
on 8188 and the Metrics preview on 18095, with expected unauthenticated 401
responses from proxies on 8088/8089. The original container IDs and native
ComfyUI PID 4152 were unchanged. An administrator must actually accept the
Windows UAC prompt during a new coordinated attempt; chat permission alone
does not grant the Windows token.

Read-only inventory and the disabled helper are retained under
`artifacts/docker-maintenance-20260914-retry2/`. No product implementation,
application deployment or release acceptance was performed in this attempt.

## Account Settings Follow-Up, 15 September

Docker Engine was already available when the account-settings continuation
rechecked it. No runtime socket was removed, no factory reset was used and no
new UAC attempt was started. All six original production containers were
retained; Gateway and ComfyUI returned 200 and the protected proxies returned
the expected unauthenticated 401.

After the account tests completed, their marked tmpfs PostgreSQL container was
stopped and auto-removed. No new image or persistent volume was created. The
same 13 application/runtime/test image identities were retained, including the
digest-pinned untagged Node image. Newly aged unused build cache older than
48 hours reclaimed **245.8 MB**. No application volume was removed.

The Windows token remains non-administrative. The VHDX still measures
**54,268,002,304 bytes (50.54 GiB)**; physical compaction remains incomplete.
The cache reclamation is not a physical VHDX saving. See
`ACCOUNT_SETTINGS_WORKSPACE_2026-09-15.md` for the test and preview identities.

## Successful Approved Attempt, 15 September

The user renewed permission and actually accepted Windows UAC. A new fixed-path,
one-shot helper (PID 26528) confirmed an administrator token and a dynamic disk
before issuing its ready record at 04:44 Moscow time. No service was stopped
before that record existed. The helper required a short-lived offline request,
an absent Docker backend, a detached dynamic disk and exclusive file access.
Previous cancelled helpers were not reused.

- Rechecked all 13 image identities. All were retained, including digest-pinned
  Node used by the test tooling; no newly redundant image was identified.
- `docker builder prune --all --filter until=24h --force` reported **1.903 GB**
  reclaimed. This is additional to the earlier 245.8 MB, not an extra physical
  saving to add to the VHDX reduction below. No application volume was deleted.
- The initial preview mount guard rejected an unexpected path representation
  before stopping anything. Exact inspection confirmed the original Windows
  source path, read-only bind, label and command. The corrected guard passed.
- Stopped the disposable preview, two proxies, Gateway, OpenWebUI, moderator
  and PostgreSQL gracefully after validating their full IDs and images. The
  preview auto-removed; the six production containers were not removed.
- Revalidated `/dev/sdd /mnt/docker-desktop-disk ext4`. Explicit `/sbin/fstrim`
  reported **18,509,824 bytes**. Stopped Docker Desktop through its CLI, shut
  down WSL and confirmed docker-desktop stopped before requesting compaction.
- `Optimize-VHD -Mode Full` on the detached VHDX (Prezeroed behavior) completed
  successfully at **04:48:50 Moscow time**. The elevated process then exited.

Exact VHDX path remains
`C:\Users\AI-SERVER\AppData\Local\Docker\wsl\disk\docker_data.vhdx`.

| Measurement | Bytes | GiB |
| --- | ---: | ---: |
| Before maintenance | 54,268,002,304 | 50.5410 |
| Immediately after compaction | 39,296,434,176 | 36.5977 |
| Immediately reclaimed | 14,971,568,128 | 13.9434 |
| After service recovery and preview | 39,329,988,608 | 36.6289 |
| Net reduction after recovery | 14,938,013,696 | 13.9121 |

The disk allocated another 32 MiB during normal service recovery. Prune and
TRIM figures are not added to these physical measurements. No fixed-size cap
or recurring maintenance was configured; future workloads can grow the disk.

Docker Engine 29.6.1 restarted normally. Before starting production services,
all six original full container IDs, image IDs and mount identities were
compared with the pre-maintenance inventory and matched. PostgreSQL and the
moderator passed health checks before Gateway started. Final states:

| Service | Original ID Prefix | State |
| --- | --- | --- |
| Gateway | c72d0a10ae38 | healthy |
| Moderator | 99f9c6573741 | healthy |
| PostgreSQL | 8a2eca953d4d | healthy |
| OpenWebUI | 78bd856eb507 | healthy |
| OpenWebUI proxy | 2e49eb301cb5 | running |
| ComfyUI proxy | 35c8b4e44ba5 | running |

HTTP checks passed: Gateway login on 8090 and 8091, native ComfyUI on 8188,
and the account preview on 18095 returned 200; unauthenticated proxy requests
on 8088/8089 returned the expected 401. Native ComfyUI retained PID 4152 and
start time 2026-09-13 18:54:47.8767687 +03:00. It was never stopped.

The read-only preview was recreated using the same cached Go image, two
existing caches, label, command and loopback port. Name remains
`ai-gateway-account-preview-20260915`; new full container ID:
`32f506b969126c30ebf0aba83cf7e570f25ef5f3df3d7276289aa45a0419a762`.
The two stopped previews from another workspace remain stopped and untouched.

Final inventory: 13 images (15.47 GB), 9 containers (7 running, 769.3 MB),
8 volumes (14.39 GB), 62 build-cache records (5.943 GB). Shared layers make
these categories unsuitable for summing physical usage. No new image or
persistent volume was created. No factory reset, application update or
deployment occurred. All required command sessions and the elevated helper
terminated. The full product and redesign goal remains open.

Evidence: `artifacts/docker-maintenance-20260915-approved/` contains the
before/after inventories, helper readiness/request/result, prune/TRIM output
and HTTP measurements. The completed helper is disabled against reuse.
