# Model Library Implementation Status

Local implementation only. Not deployed, no production migration, no real model download or API-key change performed.

## Implemented

- Catalog, descriptions, preview proxy, trained words and CivitAI version selection through the installed ComfyUI LoRA Manager API.
- Authenticated users can browse; mutations are server-side admin-only. Direct non-admin access to `/api/lm` through the ComfyUI proxy is blocked.
- The CivitAI key stays in the existing LoRA Manager settings. Browser responses expose only whether it is configured.
- Downloads use existing configured ComfyUI loras/checkpoints/diffusion_models roots, canonical model-family subfolders and version-specific directories. Existing duplicate family folders are not moved or merged.
- SafeTensor validation, unique file selection, encrypted install quotes and owner-bound durable receipts; explicit confirmation before dispatch. Lost acceptance is recoverable without automatically replaying installation.
- Windows agent disk-capacity endpoint validates resolved paths within ComfyUI models. Installation fails closed until the compatible host agent is deployed.
- Downloads are durable Gateway jobs and do not acquire GPU/mining leases.

## Verified

- Real installed LoRA Manager roots and API response shapes inspected read-only.
- Package tests for client validation, capacity checks, durable receipts and worker reconciliation passed against a disposable PostgreSQL database.
- 24 Playwright tests passed across 390/768/1440/1920 viewports: role separation, both themes, catalog/detail layout, accessibility checks, read recovery and lost-install-acceptance recovery.
- Mobile detail and desktop catalog screenshots inspected. Preview fixtures have no raster images, so real preview rendering remains unverified.

## Remaining Before Release

- Reconcile an install whose LoRA Manager progress cache was lost after restart against verified installed-file metadata/hash. Never blindly resend `download-model`, whose download ID is not an idempotency key.
- Run real preview and small controlled CivitAI download acceptance checks after installing the compatible disk-capacity agent.
- Finish frozen-source release assembly, migration 96 verification, deployment and rollback procedures. The temporary development schema is not installed in production.
- Safe delete/manual upload/description editing and automatic replacement of older versions are not implemented. Current version installation keeps old files.
- The prompt-assistant cancellation incident interrupted release preparation; see `artifacts/incident-20260920-assistant-cancel/REPORT.md`.

Local preview: http://127.0.0.1:18102/preview/model-library (admin fixture) and `/preview/model-catalog` (read-only fixture).
