# Real-photo evaluation pilot

The public source snapshot does not distribute `images/02.jpg` while its
license is under review. Corpus-dependent tests skip when that optional
fixture is absent. The manifest remains pinned to the original corpus;
do not substitute an unrelated photo for an evaluation run.

This is a small development corpus, not a representative benchmark or a model
quality baseline. The four supplied JPEGs were visually inspected by the coding
agent on 2026-09-06. Annotations are provisional and need independent human
review before they can support a release decision. No real model was evaluated
when this corpus was introduced. Do not tune prompts on these cases and then
present the same cases as a held-out quality test.

## Image provenance

| File | Credit | Source and license |
| --- | --- | --- |
| images/01.jpg | ivanovgood; source crop/color correction by Yann | [Source revision](https://commons.wikimedia.org/w/index.php?title=File:Seated_woman_with_blonde_hair-3177506.jpg&oldid=922619961), [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) |
| images/02.jpg | Christopher Campbell | [Source revision](https://commons.wikimedia.org/w/index.php?title=File:Brunette_woman_portrait_(Unsplash).jpg&oldid=1099610303), [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) as recorded for the pre-June-2017 Unsplash image |
| images/03.jpg | www.Pixel.la Free Stock Photos; alternative source credits justinleibow | [Source](https://commons.wikimedia.org/wiki/File:Coffee_cup_seen_from_above.jpg), [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/) |
| images/04.jpg | Tiia Monto | [Source revision](https://commons.wikimedia.org/w/index.php?title=File:Greenhouse_interior.jpg&oldid=688334487), [CC BY-SA 3.0](https://creativecommons.org/licenses/by-sa/3.0/) |

All four files are Wikimedia-generated 1280px thumbnails, downloaded without
additional local pixel edits. Exact download URLs, dimensions and SHA256 values
are in `manifest.json`. The fourth photograph remains CC BY-SA 3.0; the repository
code license does not replace its license. Preserve this attribution when
redistributing the corpus. No photographer or subject endorses this project.

Commons marks the second image as needing license review; retain that provenance
limitation and verify its archived CC0 grant before public distribution. The
portrait source also warns that personality rights are separate from copyright.
These fixtures are for non-sensitive visual-description evaluation, not identity
recognition, impersonation, advertising, or LoRA training on the depicted people.
The caption cases only exercise caption output and never start training.

## Annotation and review rules

`visible` contains directly inspected observations, `ambiguous` identifies
attributes where omission or a broader description is acceptable, and
`unsupported` lists salient contradictions or ungrounded claims. The lists are
not exhaustive. In particular, a claim absent from the blacklist is not thereby
correct. No filename, author, source description, or annotation is sent to the
model. The actual request uses neutral numbered references and existing
production preparation methods.

For each returned case, inspect reference summaries and final output separately.
Break concrete observations into claims, record a short verbatim excerpt, its
source image, and one of: supported, contradicted, unverifiable. Requested edits
and actions are not observations; judge them for preservation of intent instead.
Do not penalize an omitted uncertain eye color or force one hair-shade word under
mixed lighting. Definite claims about unseen details require review.

Record these dimensions for every applicable case:

- Visible-claim precision: supported / (supported + contradicted + unverifiable).
  Report the three counts as well. A zero denominator is unscored, not perfect.
- Essential detail coverage: review the case rubric and relevant visible facts;
  distinguish covered, partially covered, missing and not applicable.
- Reference assignment: correct image and role, including exact frame anchors
  versus free references. Do not pool errors across those modes.
- Preservation of the user's changes and restrictions, without unintended edits.
- Modality honesty: still pixels versus audio/video presence metadata only.
- Caption contract: exact trigger prefix, one-image scope, no previous-frame facts.

Use the manifest fingerprint, report request hashes, model/version label, policy,
reviewer and review date in the review record. Compare models blind to their
labels where practical. Resolve disputed annotations before comparing candidates;
any corpus/rubric change creates a new fingerprint and requires a new baseline.
Keep ambiguous disagreements visible rather than averaging them away.

The [offline review command](../../../../docs/VISUAL_EVALUATION_REVIEW.md) generates
pending templates bound to a model report and this corpus. It requires evidence
for every criterion, validates quoted claim sources and records disputes. Its
comparison separates no observed regression from a candidate meeting every
reviewed criterion; it does not infer the truth of a review or approve itself.

The pilot contains text-only controls, two portraits, one object and one setting.
It lacks representative demographic/wardrobe/lighting diversity, real audio/video
content, independently approved annotations, repeated-model variance measurements
and held-out cases. F06 remains open until those acceptance needs and the real
baseline/candidate review are addressed.
