# Saved Image Names

Harness tools krea_ultra and moss_image automatically use the current chat title
for generated PNG filenames. The agent does not invent a title from the prompt.
Only trusted title metadata is read, not conversation messages. Subagents use
their live parent chat title; an untitled chat gets a chat-id fallback.

The wrapper normalizes Unicode to NFC, replaces spaces with hyphens, removes a
known image extension, rejects paths/control characters and bounds the stem to
80 UTF-8 bytes. Windows device names are escaped. Output remains PNG.

The wrapper's internal HTTP request stores the normalized output_name immutably; both pipelines
return it in parameters. Workspace copies use <output_name>--<index+1>.png inside
generated/<pipeline>/<job-id>/. Without a title, krea2-image or moss-image is used.
The service's private output files and Comfy save namespace remain unchanged.

Renaming a chat affects only future jobs. retrieve reuses the recorded title, or an already delivered file for that index,
including legacy numeric PNGs. It never regenerates an image just to rename it.
Different image bytes never overwrite an existing destination. Job UUID folders
isolate repeated titles across jobs.

Named and legacy images both remain visible in chat. Three-day retention still
requires an expired completed job and an exact content hash match. Modified or
unrelated files are not removed merely because their names match.
