# Spindle

**A second life for developer conversations.**

Design baseline v1.0 · 12 November 2026 · formerly Motif

Spindle is a terminal-first workspace that turns a useful live conversation into a durable, portable decision thread, then continues that thread from a phone. IRC supplies the live room; private NNTP supplies the archive. The defining action is **Resurrect**: select the source messages, write the decision in your own words, and keep both together.

**Spindle** was selected by the project owner. The three two-syllable suggestions are **Spindle** (spin-dle, connected threads), **Patchwork** (patch-work, code and assembled technologies), and **Relay** (re-lay, continuity across devices). These are naming directions, not claims of trademark, domain, or package availability. Spindle already has uses in other software markets; check availability before a public launch.

## Problem and audience

Start with small engineering teams and open-source maintainers who work in terminals. Their problem is losing the reasoning behind a decision in a moving chat log, then repeating the discussion when another person comes online.

The initial job: “When we agree how to handle a deploy or incident, help me preserve what we decided and why, so the next developer can continue without rereading a channel.”

The demo scenario: a deploy worker retries after an acknowledgement timeout. Two developers agree to reuse the idempotency key. A third saves that decision, leaves the terminal, and adds an edge case from a phone. On return, the reply and original sources are still attached to one thread.

## Competition position

Recommend **Resurrection** as the primary Kiroween 2026 category. Reintroduce Usenet's portable article-and-thread model as useful developer memory. IRC and NNTP are still used; do not claim the protocols are literally dead. The resurrection is of an overlooked interaction model, demonstrated with actual interoperability.

**Frankenstein** is a credible alternative if the terminal-to-phone seam becomes the final build's strongest feature. Frame it as live IRC + asynchronous NNTP + modern mobile transport, with stable identity across all three. More integrations alone do not make the concept more novel.

The competition evaluates impact, Kiro implementation, design, innovation, and presentation equally. Aim for a narrow, reliable story with evidence in every area; no design can guarantee maximum points. The deadline is **4 December 2026, 23:00 Europe/Stockholm** (14:00 PST). Verify the rules again before submission. [Official rules](https://kiroween.devpost.com/rules) · [Submission requirements](https://kiroween.devpost.com/)

## Language decision

**Use Go for the gateway, protocol adapters, and Bubble Tea terminal client.** It balances networking support, concurrency, installation simplicity, and development speed for this deadline. Use a small web frontend for onboarding, accessible reading, and phone handoff. TypeScript is appropriate when frontend complexity warrants a build system; an initial browser prototype can use HTML, CSS, and JavaScript.

| Option | Fit | Decision |
| --- | --- | --- |
| Go + Bubble Tea | Strong networking, straightforward concurrency, portable executable, capable terminal ecosystem | Recommended core |
| Rust + Ratatui | Excellent resource control; more ownership and async integration work | Prefer if team Rust experience is substantially stronger |
| TypeScript + Node | Fast browser and bridge work; larger runtime and weaker native terminal distribution story | Companion UI or adapter |
| Python + Textual | Fast exploration and media tooling; more runtime and packaging work | Prototypes and utilities |
| Elixir + Phoenix | Strong always-on supervision; additional runtime and separate terminal client | Revisit for a larger hosted service |

This is a delivery judgement, not a universal performance ranking. Rust is not required for technical points. Kiro evidence should show how the tool improved a real design or correctness problem.

## Corrections to the original brief

1. **Decisions, not “IRC has no history.”** Modern IRC servers and bouncers can replay messages. Spindle preserves selected reasoning and portable threads.
2. **One identity model.** Namespace the original IRC server message ID locally; preserve NNTP Message-ID and References; map mobile receipts to the same records.
3. **One mobile transport first.** Use a labeled phone simulator for mapping tests, then Telegram Bot API through explicit pairing and thread selection. Consumer WhatsApp mirroring and iMessage relays are not equivalent official APIs.
4. **HTTPS attachments and bounded previews.** Store metadata and hashes with the decision, bytes separately. DCC, yEnc, PAR2, WebRTC, and libp2p are unnecessary for the first small-file workflow.
5. **Read-only terminal sharing first.** Use sanitized output or asciicast playback. GUI-video-to-braille streaming is a later experiment.
6. **Correct protocol handling.** Negotiate capabilities; retain server IDs and time; implement MIME, NNTP dot-stuffing, and References. Preserve code blocks. UTF-8 alone and format=flowed do not create a correct thread model.
7. **Honest Kiro evidence.** Specs prepared in another tool do not demonstrate Kiro use. Record actual Kiro sessions, changes, and validation.

## Submission-sized scope

Required: one live room; keyboard navigation; source selection; an editable decision draft; actual NNTP posting and retrieval; provenance; replies; a persistent local cache and pending operations; plain-text export; one opt-in mobile handoff; a phone-sized view; clear connection and failure states.

Secondary: PNG/JPEG previews with ASCII fallback; one short read-only terminal recording or stream attached to a decision. Include these only when reliable and useful to the demo story.

Later: additional messenger bridges, broad federation, general P2P transfers, multi-workspace administration, GUI video, and automatic AI decision extraction.

## Documentation before application implementation

Read the package in this order:

1. **brief.design.pdf** and editable **brief.design.md**: brand, UX, architecture, protocols, pipelines, and states.
2. **assets/brand/** and **assets/design/**: vector artwork, tokens, mockups, and diagrams.
3. **brief.implement.md**: phases with design references, dependencies, exit checks, and evidence.
4. **brief.instruct.md**: execution instructions for Kiro, Codex, and Claude.
5. **docs/starter/protocol-contracts.md**, **docs/design/mobile-handoff.md**, and **docs/design/media-and-sharing.md**: supporting implementation detail.

Existing application files are an unreviewed exploratory scaffold, not a completed phase or a competition-ready product. See **docs/implementation-status.md**. The original brief is preserved in **docs/archive/brief.concept.original.md**.
