# Docker Compaction, 20 October 2026

Status: completed after the user renewed Windows UAC consent. This is the
offline compaction follow-up to `artifacts/disk-maintenance-20261020-r1/`.
No product deployment, model deletion, application-volume deletion, database
mutation or recurring automation was performed during this follow-up.

## Authorization And Guards

The first, previously cancelled attempt remained cancelled and disabled.
Attempt 2 obtained administrator readiness but failed an overly strict
cross-integrity process identity check before any service shutdown. It was
cancelled and its helper disabled. Its evidence remains separate.

Attempt 3 used a fresh nonce and a 12-minute authorization deadline. The
privileged helper confirmed a real administrator token, its own SHA-256,
the fixed disk path and a dynamic VHDX. The controller checked PID, process
creation time and executable path using limited process-query access.
The local CLI wrapper was corrected to invoke `docker.exe` explicitly during
the read-only check; the affected check-only process was terminated before
any service controls were issued. The corrected preflight passed.

Gateway aggregate work counts, Harness running tasks, Ultra jobs, model
downloads and both ComfyUI queue counts were zero immediately before
maintenance. No prompt, media or conversation contents were inspected.

## Offline Operation

The controller captured all 13 existing container identities, image IDs,
mounts, restart policies and running states. The 10 running containers were
stopped gracefully, with clients before both PostgreSQL databases. None was
removed or recreated. Docker Desktop was stopped using its CLI; WSL was shut
down after confirming that docker-desktop was the only running distribution.

Only after shutdown did the controller issue the short-lived offline request.
The elevated helper rechecked the nonce, deadline, absent Docker backend,
non-reparse path, dynamic detached disk and exclusive file access before
`Optimize-VHD -Mode Full`. Compaction completed at 08:52:28 Moscow time.
Docker was not reopened while compaction was in progress.

Exact disk: `C:\Users\AI-SERVER\AppData\Local\Docker\wsl\disk\docker_data.vhdx`.

| Measurement | Bytes | GiB |
| --- | ---: | ---: |
| Before maintenance | 75,199,676,416 | 70.04 |
| Immediately before Optimize-VHD | 75,191,287,808 | 70.03 |
| Immediately after Optimize-VHD | 47,930,408,960 | 44.64 |
| After all containers recovered | 47,963,963,392 | 44.67 |
| Final verification, length and NTFS allocation | 48,064,626,688 | 44.76 |

Optimize-VHD reclaimed 27,260,878,848 bytes (25.39 GiB). At final verification
the disk was 27,135,049,728 bytes (25.27 GiB) smaller than before maintenance,
after normal post-start growth. TRIM and Docker prune counts are not added
to these physical disk measurements. Windows reported 906,684,616,704 bytes
free on C: at final verification. System-wide free space can change with
other concurrent activity and is not an isolated compaction measurement.

## Recovery

All 10 original running containers recovered with matching full container
IDs, image IDs, mounts and restart policies. All 8 configured healthchecks
were healthy; the other 2 containers have no healthcheck. This includes both
Gateway and InterMiner PostgreSQL databases, Harness, Ultra, egress,
moderator, InterMiner Fleet, the existing preview and the ComfyUI proxy.
The 3 originally stopped containers, including the obsolete Docker inference
worker, remained stopped. No Compose recreation was used.

Local and public Gateway `/healthz` and `/readyz` returned HTTP 200.
Native ComfyUI `/system_stats` returned HTTP 200. The native ComfyUI process
retained PID 21600 and start time `2026-10-19T19:12:03.4622044Z`; SRBMiner
retained PID 26932 and start time `2026-10-20T04:26:06.4449917Z`.
Neither native process was stopped, restarted or otherwise controlled.

The elevated helper exited. Its launcher, controller and helper are disabled
against reuse. All command sessions terminated. Evidence is in
`artifacts/disk-maintenance-20261020-r1/compact-attempt3/`, including the
before/after sanitized inventories, readiness/request/result, controller
result and final verification.
