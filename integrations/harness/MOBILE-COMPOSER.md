# Mobile Composer

The composer remains the native Harness editor. Presentation changes must not
replace its DOM, copy drafts to another store, submit messages, alter the native
Enter/IME behavior, or change file uploads and queue ownership.
The primary action stays contextual: send or square Stop, never an additional
duplicate primary action added by the presentation plugin.
New empty chats use the same bottom-anchored input placement on phone and desktop.
The starter scroll body uses normal start alignment with an automatic top margin
on the composer seat, rather than centered overflow-prone alignment. Its extra
starter bottom padding is removed; low windows remain scrollable.

At widths up to 720px, the input scrollport is height-limited whether focused or
not. Empty/short inputs reserve 96px without the keyboard and at least 64px with
it, on the editable surface itself so the entire blank area accepts focus. Long
draft detection discounts that minimum height, rather than treating empty space
as text. Long text scrolls inside it. A long draft exposes a native-chevron collapse
button through `conversation.input.overlay`; collapsing hides only the editor,
not the send/stop controls. The DOM and attachments remain mounted. Expanding
restores native focus in the tap gesture and restores the previous scroll offset.
Desktop breakpoint changes and session changes clear the fold state.

The shared overlay anchor is also used by slash/reference menus. The fold button
is suppressed while a native trigger menu is open. In both states it sits above
the composer's right corner: a 44px target and an 8px gap occupy reserved space,
not the text or attachment row. Only tall drafts expose it. A folded scrollport
has zero height but keeps intrinsic editor layout measurable, so shortening the
draft also removes the button and unfolds the editor.
The control is icon-only in both states. Its action remains named through title
and aria-label; no visible expand-message sentence is shown.

One viewport publisher owns visualViewport height/top variables and a separate
keyboard flag. The latter requires mobile text focus, a meaningful height loss
and no pinch zoom. A confirmed unfocused resize resets the height baseline.
With the keyboard open, the conversation title row and secondary composer stats
are hidden; chat tabs, sending, stopping and inner scrolling remain available.
No transcript scroll commands are added.

The extra pending-correction sentence is removed from the native queue patch,
not hidden by a broad status selector. Queue contents and edit/remove/steering
controls remain native; sending and error/recovery statuses are unaffected.

`composer-layout.test.mjs` covers geometry, baseline, coalescing and cleanup.
Browser checks use immutable candidate assets, synthetic content and an emulated
visual viewport. They do not prove physical Android/iOS keyboard or IME behavior;
device verification remains a separate acceptance step. Deployment requires a
new explicit user command after the preview is reviewed.
