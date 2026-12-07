# DLSS Community Runtime Installation

Update: activation completed later the same day. See
[DLSS activation report](DLSS_ACTIVATION_2026-09-21.md) for the production release,
native feature-18 tests, lifecycle patch and end-to-end video result. The
installation-only state below is retained as the original checkpoint.

The user explicitly requested installation of the available community DLSS
implementation instead of waiting for an official package.

## Installed

- Node: https://github.com/Blueforcer/ComfyUI-DLSS5-Enhancer
- Commit: `796ed5927a202ba50b5c929cd08e16b365041162`.
- Destination: `C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer`.
- Runtime: Merserk DLSS 5 Visual Enhancer v3.0, the version targeted by this node.
- Source archive: https://github.com/Merserk/dlss5-visual-enhancer/releases/download/v3.0/DLSS.5.Visual.Enhancer.v3.0.zip
- Archive SHA-256: `6F0590D81677484F4ECDFAA5C44FC2A0E1A3835D33EEFC59D656E6C3BCF35F6A`, matched the GitHub release asset digest.
- Seven runtime/FFmpeg files, 676446320 bytes total. Existing Python dependencies were sufficient; no pip changes.
- The archive was already present from the earlier inspection; it was not downloaded again.
- Extraction used an exact seven-entry allowlist, no overwrite, and a pinned archive hash.

## Verification

- Windows Defender command-line custom scan completed with exit 0 and no threats detected. No exclusions or protection changes were made. This is not proof that an unsigned runtime is safe.
- `nvngx_dlss.dll` has a valid NVIDIA signature; the NR library, worker, ReShade, RenoDX and FFmpeg binaries are unsigned. Per-file hashes/signatures are in `artifacts/dlss5-community-20260921/runtime-manifest.json`.
- Installed file hashes matched the staged manifest.
- All 18 Python sources parsed successfully.
- The node's runtime-discovery code finds the complete runtime and both FFmpeg executables.
- No native runtime binary or GPU self-test was executed.

## Activation Pending

At 05:18 MSK production still had one active generation, one active GPU work
record, and one running ComfyUI prompt. ComfyUI was not restarted. The node will
be discovered on a subsequent controlled restart.

Existing `ComfyUI-RH-DLSS5`, `models/dlss5`, original workflows and Gateway flags
were left unchanged. Blueforcer uses different node types and a version-4 worker
protocol; do not drop its worker into the RH runtime directory.

Before enabling in Gateway, perform an idle-window GPU smoke test, confirm actual
feature-18 evidence and output, and verify interruption/worker exit and mining
recovery. The worker handshake/frame reads are blocking; test bounded cancellation
rather than assuming that the presence of an abort method guarantees prompt cancellation.

Installation metadata and the reproducible extraction script are in
`artifacts/dlss5-community-20260921`. No background restart or test was scheduled.
