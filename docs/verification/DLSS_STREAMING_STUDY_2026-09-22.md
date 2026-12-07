# DLSS streaming investigation

## Conclusion

Streaming exists in BOTH installed plugins. Switching to RIFE is not required
merely to avoid materializing the interpolated output as a float32 batch.
The Gateway currently chooses the IMAGE branch, which defeats this advantage.
This investigation does not change production, the workflow or memory limits.

## Scope and evidence

- RunningHub plugin: C:/Work/ComfyUI/custom_nodes/ComfyUI-RH-DLSS5,
  upstream https://github.com/RH-RunningHub/ComfyUI-RH-DLSS5,
  installed HEAD bb044f99ff6b64e6eab3ed180d39708ef5dc0889, with existing local
  worker lifecycle guards. No update or checkout was performed.
- Enhancer: C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer,
  upstream https://github.com/Blueforcer/ComfyUI-DLSS5-Enhancer.
- Live object_info confirms RH_DLSS5FrameInterpolation, RH_DLSS5Enhance,
  DLSS5EnhanceVideoFile, LoadVideo and SaveVideo are registered.
- Reviewed Python graph, decoder, encoder, cascade, IMAGE allocation, and
  lifecycle call sites. Proprietary NVIDIA DLL internals were not audited.
  Plugin branding is not proof of NVIDIA certification or identical hosted
  RunningHub runtime configuration.

## Current Gateway path

internal/gateway/aihub_minimax.go:343 sends `image` to
RH_DLSS5FrameInterpolation, consumes IMAGE output, adds the missing tail with
ImageFromBatch/RepeatImageBatch/ImageBatch, then optionally invokes
DLSS5EnhanceImages and finally VHS_VideoCombine.

fg.py:593 interpolate_frames allocates the complete float32 output at line 609.
Enhancer nodes/enhance_images.py:88 independently allocates another complete
float32 output while retaining input. Gateway's 512,000,000-pixel checks are
application guards, not a DLL-imposed maximum length. One RGB float32 tensor
at that threshold alone occupies 6.144 GB (5.72 GiB), excluding inputs, copies,
ComfyUI cached results and native D3D12 allocations.

## Available streaming paths

1. RH FG: file-backed VIDEO -> build_source -> ChunkedVideoReader ->
   SequentialSource -> interpolate_stream_from_source -> StreamEncoder ->
   file-backed VIDEO. Decoder reads 32 RGB8 frames per chunk. At 768x1408,
   one raw chunk is 99 MiB, not a bound on total process memory. Copies,
   decoder buffers, native resources and disk page cache remain additional.
2. FG 2x uses a sequential pass. FG 3x/4x uses cascaded 2x grids; non-final
   RGBA8 grids are written to scratch files and read using a read-only memmap.
   This shifts storage to disk, not zero resource usage. At 768x1408 and 720
   source frames, the first 1439-frame intermediate is approximately 5.80 GiB.
3. RH Enhance VIDEO also has a chunked decoder and streaming encoder branch
   (_run_frames_stream). Its IMAGE branch retains the whole output batch.
4. Blueforcer DLSS5EnhanceVideoFile explicitly supports file -> decode ->
   continuous DlssSession -> encode -> mux. Two queues have 1-3 slots chosen
   against a 384 MiB nominal queue budget. This is not a whole-process ceiling:
   active frames, temporal guide, worker, codec and minimum-one-slot allocation
   add memory. Frames are processed in one temporal session, not independent
   clips with reset history at every chunk boundary.

## Conditions and risks before integration

- A VIDEO object is not sufficient: if no backing path/probe is available,
  RH calls video.get_components(), materializing the whole source. Production
  must require proven file-backed streaming and refuse a silent full-decode fallback.
- Do not connect IMAGE and VIDEO inputs together: both branches execute.
- Do not convert the streamed VIDEO back to IMAGE for later nodes. NR and
  optional RTX processing must also have bounded-memory paths, or retain their
  own limits. Upstream generation tensors may still remain in ComfyUI's cache.
- Preserve the final frame duration. FG emits (N-1)*M+1 frames, whereas the
  Gateway currently extends the tail to N*M. Moving branches must retain this
  behavior in the encoder, without rebuilding a complete IMAGE batch.
- videoout.py StreamEncoder's source-audio branch uses `-shortest` with audio
  stream copy. A shorter audio track can cut the video. Generated/replaced audio
  and original audio must be handled distinctly; test final timestamps.
- StreamEncoder hardcodes libx264, medium, CRF 18 and yuv420p. A direct switch
  would ignore the user's output quality setting and introduce extra lossy
  intermediate encoding. Use controlled intermediate quality and final encoding.
- The decoder's stdout.read and encoder's stdin.write are blocking without
  per-operation deadlines. Existing FG-worker guards do not automatically guard
  these separate FFmpeg processes. Add cancellation/deadlines/process cleanup.
- Decoder packet counts are not universally frame counts; VFR, rotation and
  truncated inputs need explicit normalization/validation. Do not assume the
  streaming helper is a general robust media ingestion layer.
- Budget free scratch disk, retain ownership/path isolation, remove partial
  outputs on failure, and publish only verified complete results. SaveVideo or
  the file-node output must be wired into Gateway output ownership/history;
  a text path alone is not a result visible to the user.

## Verification performed

Independent CPU-only check: artifacts/dlss-stream-study-20260922/check.py.
PASS: real FFmpeg decodes 35 frames across a 32-frame chunk boundary.
PASS: mocked two-stage FG writes an intermediate grid to disk and removes it
on normal completion and generator cancellation. Native interpolation was not
executed; these are not GPU performance, quality or full cancellation tests.
Author pytest suite could not run because the Comfy Python has no pytest;
no packages were installed into production to work around this.

## Recommended integration

Keep the installed DLSS runtime. Introduce an explicitly file-backed video
postprocessing stage using its existing streaming interfaces. Preserve one
temporal session, frame count, audio and quality, and guard all child processes.
Replace the aggregate pixel limit only for this proven streaming route with
per-frame, scratch-space and runtime budgets. Keep the IMAGE-path limit.

Acceptance: 768x1408 at 11 and 30 seconds, 2x/3x/4x, FG alone and with NR,
audio absent/short/equal/long, correct duration and timestamps, cancellation
at decode/FG/encode, insufficient disk and worker failure; measure peak RAM,
VRAM and scratch usage, verify zero orphan processes and mining recovery.
