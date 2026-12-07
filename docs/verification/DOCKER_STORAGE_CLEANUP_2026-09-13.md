# Docker Storage Maintenance

Follow-up: [2026-09-14 maintenance](DOCKER_STORAGE_MAINTENANCE_2026-09-14.md).
Downtime permission was subsequently received. An offline attempt waited for
Windows UAC and was cancelled without compaction; all services were restored.
The original pending-permission account below describes the state on 2026-09-13.

Date: 2026-09-13. User explicitly requested removal of unnecessary Docker images
and compaction of Docker storage. Cleanup is complete for the selected verified
test resources; offline VHDX compaction is pending permission for service downtime.

## Completed

- Inspected `docker system df -v`, stopped container commands and mounts, image
  references and the actual Docker WSL disk. No blanket `system prune --volumes`
  or removal of application data was used.
- Removed 31 exited test/preview containers bound to this workspace. Each full
  ID, exited state, test command and workspace bind was revalidated before
  `container rm`, without force or volume deletion. Two older previews bound to
  `C:\ai-access-gateway`, outside this workspace, were left alone.
- Removed six unused specialized test images after checking their tags/full IDs
  and absence of referencing containers: comfy-storage-race, comfy-guard-test,
  comfy-guard-tests, inference-outcomes-test, inference-readiness-test and
  runtime-readiness-test, with their previously inventoried dated/local tags.
- Pruned seven untagged unused images older than 24 hours (Docker reported
  237.9 MB reclaimed). Current service images and reusable test/build images stay.
- Pruned unused builder cache older than 48 hours (Docker reported 2.022 GB).
- Read the Go build cache README in four old volumes before deleting them, then
  rechecked that no container referenced any of them. Removed only
  `gateway-f08-gocache-20260907`, `ai-gateway-go-cache`,
  `ai-gateway-profile-go-build-cache` and `ai-gateway-go-build-cache`.
  The current `ai-gateway-f04-go-build-cache`, module caches and application
  volumes were retained. Reclaimable cache is not automatically unwanted data.
- Verified the Docker data mount `/mnt/docker-desktop-disk` in docker-desktop
  WSL, ran a dry-run, then targeted `fstrim --verbose` at that mount only.
  TRIM reported 11,851,186,176 bytes (11 GiB). This is not proof that the Windows
  VHDX file shrank, and must not be added to prune totals as independent savings.

## Final Evidence

The six production containers retain their exact IDs, images, start timestamps,
restart policies and health states from the pre-cleanup snapshot. Gateway,
moderator, PostgreSQL and OpenWebUI are healthy; both nginx proxies are running.
No production container or Windows ComfyUI process was stopped by these actions.
No software version was deployed or changed. All release gate fixture labels
have zero containers, images and networks remaining.

Final `docker system df`:

| Category | Count | Active | Size |
| --- | --- | --- | --- |
| Images | 13 | 6 | 15.47 GB |
| Containers | 8 | 6 | 769.2 MB |
| Volumes | 8 | 5 | 9.607 GB |
| Build cache | 104 | 0 | 8.092 GB |

Shared layers mean category sizes and reclaimed totals should not be summed
as a measurement of physical Windows disk savings.

## Pending Compaction

Actual file: `C:\Users\AI-SERVER\AppData\Local\Docker\wsl\disk\docker_data.vhdx`.
Initial length was 53,966,012,416 bytes. After tests, cleanup and TRIM it remains
54,268,002,304 bytes (about 50.5 GiB), with ordinary Archive attributes. Thus
physical compaction is explicitly NOT complete.

`Optimize-VHD` and Docker Desktop CLI stop/start are installed. Microsoft requires
the VHD to be detached or mounted read-only for compaction. See
[Optimize-VHD](https://learn.microsoft.com/en-us/powershell/module/hyper-v/optimize-vhd?view=windowsserver2025-ps)
and [Docker Desktop CLI](https://docs.docker.com/desktop/features/desktop-cli/).

An asynchronous approval question was sent for a short Docker/WSL stop and
subsequent restart of Gateway, PostgreSQL, OpenWebUI, the moderator and proxies.
No answer has arrived as of this report. Do not stop Docker/WSL without that
approval, force-detach a mounted disk or claim compaction from TRIM alone.
After approval: revalidate current workloads/containers and the exact disk,
quiesce/stop only the approved services, stop Docker Desktop, confirm the disk
is detached, compact that disk, restart Docker and verify original service IDs,
health and actual disk size. Do not stop the native Windows ComfyUI process.
