# Harness rc.5 and plugin compatibility assessment

Date: 2026-11-04

Production was updated to `@deepseek-ai/dsh@0.2.1-rc.5` after the checks below.
The admin profile has managed `dsh-context@0.81.0` and
`@michengai/dsh-skills-manager@1.2.29`; user profiles do not receive these
plugins. Admin plugin automatic updates are disabled. Backups and the previous
images remain available.

## What was tested

- The permanent `scripts/build-harness-rc5.ps1` now builds Harness, the
  user image and the image service from repository sources with rc.5 and
  locked npm/pnpm dependencies. The Ghidra input is verified by SHA-256;
  Alpine package versions are not repository-snapshot pinned.
- The source-built images passed 64 Harness tests, 6 settings/plugin-profile
  tests, 46 image-service tests, the two-tenant isolation/expiry test, mobile
  and desktop UI checks, plugin UI checks, Ghidra analysis, and an alpha-to-rc.5
  synthetic profile migration with history and attachment. A subsequent live
  GPU probe on the source-built admin image completed text, Krea generation,
  image delivery/retrieval, compaction and text re-entry; the mining process
  resumed and reservations cleared. The source-built admin and user images were
  deployed after fresh backups. The separate image service was not replaced.
- A synthetic alpha.2 profile containing a chat and attachment was upgraded
  to the full rc.5 candidate on the same isolated volume. The chat, attachment
  and Russian locale remained visible. Other profile combinations and rollback
  migrations have not been proven by this single case.
- REA MCP catalog, `open_binary`, and `binary_overview` succeeded on a tiny
  compiled fixture; the overview used Ghidra 12.1.4 in an offline container.
- The two pinned context/skills plugins were installed with scripts disabled
  in a disposable profile. Context Insights displayed synthetic session data
  on mobile without horizontal document overflow; Skills Manager opened its
  settings page. The regular mobile fixture also passed with both installed.
  Their UI remains English, tenant isolation and state-changing features are
  unverified, and no production plugins were installed.
- After explicit permission, the full rc.5 candidate completed a real text,
  Krea image generation, image delivery and retrieval, compaction, and text
  re-entry probe. GPU reservations cleared and the miner resumed. This was run
  before deployment against the full candidate, without the later UI plugins.
- A synthetic alpha profile also survived upgrade to the managed-plugin image
  and rollback after restoring its original package manifest. This does not
  prove rollback of every possible profile or all future schema migrations.
- A later full experimental candidate was built on the existing production
  images using rc.5 dependencies and separately adapted file/chat/upload
  patches (`artifacts/harness-rc5-full-compat.Dockerfile` and
  `artifacts/harness-users-rc5-compat.Dockerfile`). These image-layer swaps
  are experimental, not a production build pipeline.
- The initial full candidate crashed on first use because the Koffi glibc
  addon was loaded under Alpine. The existing exact-version musl loader patch
  and an explicit require check were restored; the corrected candidate passed
  the full mobile fixture. All 64 bundled UI/backend unit tests passed.
- The user candidate initially lost upload expiry registration because the
  admin implementation replaced the user-specific file handler. Preserving
  the user handler fixed the issue. The two-tenant runtime test then passed,
  including isolation, model lease identity, upload expiry and revocation;
  11 policy/workspace tests and the mobile/desktop user UI fixture also passed.
- No real GPU job, native model switch, production session migration, live
  plugin behavior, or REA tool operation was validated by these tests.
- The existing managed-settings build patch rejects rc.5 because its upstream
  settings implementation changed. A candidate without that patch builds and
  starts; this is not proof that the full production policy is preserved.
- On a synthetic HTTPS fixture, the model catalog, theme persistence, page
  reload, and browser runtime error checks passed.
- On the same fixture, the mobile UI test passed for language persistence,
  settings, model catalog, file send, streaming, cancellation, history,
  keyboard-height layout, drawers, and the desktop settings view. The settings
  navigation in rc.5 now goes through the account menu.
- A disposable profile installed `dsh-context@0.81.0`,
  `@michengai/dsh-skills-manager@1.2.29`, and the Deep Whale theme packages
  with lifecycle scripts disabled, and the base web process started. Plugin
  UI behavior, permissions, and compatibility were not verified.

These fixture tests do not validate real GPU admission, model unloading,
multi-user isolation, retained chats, REA/Ghidra, Krea/MOSS generation,
attachments at production sizes, or the full production image layer chain.
The rc.5 settings migration and rollback on real profiles also remain untested.

## Plugin notes

- [dshfind](https://dshfind.com/en): external marketplace, not an npm plugin;
  investigate outbound access and untrusted listings before integration.
- [dsh-image-gen](https://github.com/shanliuling/dsh-image-gen): direct ComfyUI
  access could bypass Gateway admission, authorization, and history. It needs
  an adapter to existing services, not direct production access.
- [dsh-better-sidebar](https://github.com/omdsh-dev/DSH-better-sidebar):
  requires an rc-era Harness; check against our mobile and file UI.
- [dsh-mnemon](https://github.com/omdsh-dev/dsh-mnemon): verify tenant-scoped
  storage, retention, external connections, and migration before enabling.
- [dsh-im](https://github.com/xmanrui/dsh-im): external messaging and secrets;
  no account was connected. Verify its declared compatibility and access model.
- [dsh-skills-manager](https://github.com/MichengAI/dsh-skills-manager): the
  package is scoped `@michengai/dsh-skills-manager`; review skill writes and
  isolation. The unscoped namesake is a different package.
- [dsh-context](https://github.com/bowenliang123/dsh-context): verify actual
  rc.5 UI and ensure conversation metadata remains private to each user.
- [dsh-deep-whale](https://github.com/Small-tailqwq/dsh-deep-whale): separate
  theme packages rather than one `dsh-deep-whale` package; check mobile styling
  and the artwork license before distribution.

Third-party plugins run code in the Harness environment. Installation should
follow source and dependency review and must preserve per-user isolation.

## Release gate

Continue testing plugin write operations and per-user isolation before enabling
them for ordinary users. REA, GPU handoff, migration, and user isolation were
verified as described above; additional production workload diversity remains a
residual risk. The experimental compose projects used synthetic volumes and
were removed.
