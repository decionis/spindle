# Spindle  -  design brief

Design baseline v1.0 · 12 November 2026

**Status:** Documentation baseline. Application scaffold is unreviewed. Mockups illustrate intended behavior.

A second life for developer conversations.

## Contents

- [D01: A decision worth keeping](#d01)  -  PDF page 2
- [D02: Build evidence for the judges](#d02)  -  PDF page 3
- [D03: Spindle, built with Go](#d03)  -  PDF page 4
- [D04: One gateway, two kinds of time](#d04)  -  PDF page 5
- [D05: Identity survives the handoff](#d05)  -  PDF page 6
- [D06: Saved must mean saved](#d06)  -  PDF page 7
- [D07: A quiet terminal workspace](#d07)  -  PDF page 8
- [D08: A room with a memory](#d08)  -  PDF page 9
- [D08A: The first thirty seconds](#d08a)  -  PDF page 10
- [D09: Take only the thread you choose](#d09)  -  PDF page 11
- [D10: Media that respects the terminal](#d10)  -  PDF page 12
- [D11: Share the terminal, read-only](#d11)  -  PDF page 13
- [D12: A calm, living phosphor](#d12)  -  PDF page 14
- [D13: Controls with predictable behavior](#d13)  -  PDF page 15
- [D14: Design the moments that fail](#d14)  -  PDF page 16
- [D15: Deliver the smallest complete proof](#d15)  -  PDF page 17
- [D16: Show how Kiro changed the work](#d16)  -  PDF page 18
- [D17: The package and its sources](#d17)  -  PDF page 19

<a id="d01"></a>
## D01  -  A decision worth keeping

The useful unit is the decision and its original context. A chat log alone does not tell the next developer what to do or why.

### Who it serves

Start with small engineering teams and open-source maintainers who already work in terminals. The first job is preserving the reasoning behind a deploy, incident, or architecture choice for the next person coming online.

### The defining action

Resurrect lets a person select 1-12 messages, write a title and decision in their own words, and preserve the sources as a real NNTP article. Replies remain attached to the same thread across terminal and phone. The system does not silently infer a decision with AI.

### One memorable scenario

A deploy worker retries after a lost acknowledgement. The team agrees to reuse the idempotency key. Save that reasoning, step away, add an edge case from a phone, and return to the same thread with context intact.

### What makes it different

Threaded chat and modern IRC clients already exist. Spindle's proposed distinction is deliberate promotion into an independently readable Usenet article with source provenance and a mapped mobile reply. Demonstrate this seam; do not claim to have invented threads or chat history. Zulip is a useful comparison, not a feature checklist to copy. [S10]

**Design note:** Submission scope: one room, one archive, one paired phone path. Media and read-only terminal sharing are secondary. The application scaffold is unreviewed; these pages specify intended behavior.


<a id="d02"></a>
## D02  -  Build evidence for the judges

Recommend Resurrection. Bring Usenet's portable discussion model back into a developer's daily workflow. Keep Frankenstein as an alternative if the phone/protocol combination becomes the strongest working proof.

| Criterion | Weight | Evidence Spindle should provide |
| --- | --- | --- |
| Potential impact | 20% | A real developer task, small user evaluation, and a clear account of what improved. |
| Kiro implementation | 20% | Actual specs, steering or hooks that helped solve a concrete correctness or workflow problem. |
| Design | 20% | One coherent keyboard-to-phone journey, with deliberate empty, loading, offline and failure states. |
| Innovation | 20% | A real NNTP article carrying selected IRC provenance and correctly mapped mobile replies. |
| Presentation | 20% | A repeatable, concise demonstration showing the entire task and why it matters. |

### Fit, without exaggeration

IRC and NNTP remain active technologies. Describe the resurrection as a renewed use of an overlooked interaction model, not a false claim that the protocols disappeared. Combining extra services does not automatically increase novelty or points.

### Submission facts checked 12 November

The current deadline is 4 December 2026 at 23:00 Stockholm time (14:00 PST). A qualifying entry needs meaningful Kiro use, a working project, a public GitHub repository with an open-source license and root .kiro directory, and a public YouTube demo under three minutes. The entrant must verify eligibility and the current rules before submitting. [S01, S02]

**Design note:** No score or prize is guaranteed. The strategy is to maximize credible, demonstrated strength across the rubric rather than promise a numerical outcome.


<a id="d03"></a>
## D03  -  Spindle, built with Go

Spindle is the selected working name: a small tool that brings separate threads together. Go is the recommended core language for this deadline and networking-heavy product.

| Two-syllable word | Pronunciation | Why it fits |
| --- | --- | --- |
| Spindle · selected | spin-dle | Thread continuity, a tangible tool, and a concise developer-friendly command. |
| Patchwork | patch-work | Code patches and a Frankenstein assembly of useful technologies. |
| Relay | re-lay | Continuity and handoff between terminal and phone. |

### Go + Bubble Tea: preferred

Use Go for the gateway, protocol adapters, persistence workers and terminal client. Its network stack and concurrency model fit the problem; distributing a compiled executable keeps the first installation approachable. Bubble Tea supplies the terminal application model. This is a delivery judgement, not a benchmark claim. [S08]

### When to choose the alternatives

Rust + Ratatui is attractive for tight resource control if the team is materially faster in Rust. TypeScript is a good web/bridge companion but brings a runtime and frontend tooling to the core. Python + Textual helps exploration and media tools; Elixir + Phoenix becomes more interesting for a larger hosted, supervised service.

### Keep the stack small

Start with a Go gateway, Bubble Tea TUI, semantic HTML/CSS and a small browser client, plus SQLite for local cache/outbox. Introduce TypeScript when frontend complexity justifies it. Use independent IRC/NNTP servers; do not make writing production replacements the hackathon's main problem.

**Design note:** Naming availability is not cleared. Spindle already appears in other software markets. Retain the descriptive subtitle and check the chosen domain, package and trademark context before public launch.


<a id="d04"></a>
## D04  -  One gateway, two kinds of time

Live messages and durable decisions have different delivery needs. A personal gateway coordinates them while each protocol retains its own identity and acknowledgement.

![One gateway, two kinds of time  -  design illustration](../../assets/design/architecture.svg)

### Deployment boundary

The first build has one personal gateway identity, its authenticated IRC connection, NNTP access, and one paired phone account. TUI and browser views use the same command layer. A separately running gateway can outlive the terminal UI; a closed UI is not an automatic mobile-sharing instruction.

### Authority and hosting

NNTP is authoritative for posted articles. SQLite holds cache, source links, operations and pending deliveries. Use loopback fixtures for reproducibility; use independent Ergo and private NNTP servers for compatibility proof. Hosted phone access requires HTTPS and authenticated device sessions. Multi-account team administration is a later scope.

**Design note:** Detailed seams and starter Go interfaces: docs/starter/protocol-contracts.md. Fixtures are never presented as production servers or independent interoperability evidence.


<a id="d05"></a>
## D05  -  Identity survives the handoff

Keep display text separate from identity. Every surface must agree which source event, decision, reply and delivery it is talking about.

| Record | Identity | Contract |
| --- | --- | --- |
| Source event | Network + original IRC msgid | Preserve opaque case-sensitive server IDs, time, attribution and a safe source snapshot. |
| Operation | Workspace + operation ID | Persist before sending; keep a canonical payload hash; reject conflicting key reuse. |
| Article | NNTP Message-ID | Stable across retries; independent of editable title or display name. |
| Reply | Message-ID + References | Keep the root-to-parent lineage; show missing parents explicitly until available. |
| Provider receipt | Provider + account/chat + message ID | Map the phone reply to its original thread; never use whichever thread is currently open. |

### IRC boundary

Negotiate capabilities before using message tags, echo receipts, server-time or history. Use the current reply tag where supported. Missing capability support must be visible. Enforce byte limits at UTF-8 boundaries and handle reconnects without duplicating received events. [S05, S06]

### NNTP boundary

Use tested MIME serialization for non-ASCII headers and text bodies, correct dot-stuffing, real POST acknowledgement, paginated overview, and article retrieval. Preserve code indentation. Subjects are labels; References create the thread. format=flowed is not a threading mechanism. [S07]

**Design note:** A source selection may support more than one intentional decision. Deduplicate retries by operation ID, not permanently by the selected source set. Starter contracts and a wire example are included in docs/starter/.


<a id="d06"></a>
## D06  -  Saved must mean saved

The UI reports a confirmed archive result, not just a button click or a successful cache write. Live-room and mobile announcements are separate deliveries.

![Saved must mean saved  -  design illustration](../../assets/design/lifecycle.svg)

### Reserve, post, confirm

Reserve the operation and payload in a local transaction. The worker posts the intended Message-ID. On an uncertain acknowledgement, look up that same article and verify its expected content before retrying. Persist the receipt, then enqueue announcements separately.

### Retry without rewriting history

Retain operation IDs across reconnects and restarts. Return an existing result for the same payload; reject a conflicting payload. Preserve a pending draft when offline. Do not claim a distributed transaction or transport-level exactly-once delivery across IRC, NNTP and Telegram.

### User-visible recovery

If NNTP succeeds but an IRC announcement fails, say the decision is saved and the announcement is pending. If NNTP fails, keep the draft with a retry action. A duplicate inbound update must not create another reply. Expired mobile access stops new deliveries without erasing the archive.

**Design note:** Acceptance emphasis: lost acknowledgement, crash recovery, payload conflict, repeated provider update, and failed local persistence. These matter more than a large feature count.


<a id="d07"></a>
## D07  -  A quiet terminal workspace

Make the primary task possible without leaving the keyboard. Distinguish navigation from typing, and keep selected context visible while writing a decision.

![A quiet terminal workspace  -  design illustration](../../assets/design/ui-terminal.svg)

### Layout and focus

At 120×36 cells, show room navigation, live messages and a decision pane. At 80×24, show one active pane with a visible switch. Focus, selected messages, unread items and saved sources each need a text or shape cue. Rendering and media work must not block network events.

### Key contract

j/k or arrows navigate; Space selects; Tab changes panes; c composes; r opens the decision editor; a replies; h opens handoff; / searches; Esc cancels; Ctrl+C exits. In a text field, ordinary letters always type. Show the current mode and available actions near the input.

### Accessible fallback

Support NO_COLOR, readable ASCII fallbacks and terminal resizing. Do not let network text control the user's terminal. Preserve an unsent draft after disconnect and distinguish a local draft from a delivered message.

**Design note:** The illustration is a design mockup with fictional messages. Actual keyboard behavior and supported terminal capabilities must be verified in P3.


<a id="d08"></a>
## D08  -  A room with a memory

The website explains the promise; the workspace proves it. Use the same vocabulary, colors and source-first decision model across both.

![A room with a memory  -  design illustration](../../assets/design/ui-workspace.svg)

### Website

Lead with “Good conversations deserve a second life.” Follow with a concrete chat-to-decision illustration, one primary Try the demo action, and a short three-step explanation. Keep architecture and connection details optional. The companion ui-website.svg supplies the full landing-page direction.

### Workspace

Pair live messages with a durable decision pane. Selection reveals the Resurrect action; the editor asks what was decided and why. Original context is expandable. Replies, export and phone handoff stay with the chosen thread. Use a helpful empty state, retained form input on errors, and separate connection status.

### Responsive behavior

Desktop uses two content columns and a narrow room rail. Tablet collapses the rail. Phone stacks the task, then offers a dedicated selected-thread view. Validate 390, 768, 1280 and 1440 px; do not shrink every control to fit.

**Design note:** Design mockups are not application screenshots. Component and keyboard contracts are in D13. Standalone website and workspace SVGs are included as editable assets.

![Website direction  -  design illustration](../../assets/design/ui-website.svg)


<a id="d08a"></a>
## D08A  -  The first thirty seconds

One promise, one primary action, and a concrete illustration of the transformation. The website introduces the product without requiring a visitor to understand its protocols first.

![The first thirty seconds  -  design illustration](../../assets/design/ui-website.svg)

### Lead with the outcome

The hero describes keeping useful conversations alive. Its illustration shows a specific exchange becoming a decision with sources, rather than a decorative generic terminal.

### Make the next action obvious

Use one prominent demo action, a quieter workspace link, and a copyable terminal command. Ensure every action corresponds to a real, available destination when the website is implemented.

### Explain progressively

Follow the hero with talk, preserve, continue. Put technical architecture, hosting and limitations in an accessible secondary area. Keep keyboard focus, mobile target sizes and readable text consistent with D13.

**Design note:** Standalone editable vector: assets/design/ui-website.svg. This page is a design mockup, not a screenshot or claim of an available application.


<a id="d09"></a>
## D09  -  Take only the thread you choose

Handoff is deliberate. Show the selected decision and named destination before sharing; becoming idle only suggests the action.

![Take only the thread you choose  -  design illustration](../../assets/design/ui-phone.svg)

### Pair and scope

Start with one Telegram bot and an explicitly chosen test identity. Use an authenticated, expiring pairing code; bind exact account/chat IDs, not names. Share only the chosen thread. The phone browser view also needs a scoped authenticated session when hosted.

### Map the return

Persist outgoing provider receipts with the NNTP root. Validate and store each incoming update before acknowledging it, deduplicate update IDs, then post a reply with the original References. Wrong-thread or revoked mappings fail visibly. Long polling and secret-validated HTTPS webhooks are alternative receive modes. [S09]

### An honest demonstration

Use a clearly labeled local simulator before real integration. A loopback view is not a physical-phone deployment. Bot and bridge paths must not be advertised as preserving end-to-end encryption. WhatsApp, SMS, iMessage and Matrix are later adapters with distinct operating constraints.

**Design note:** Full provisioning, pairing, polling/webhook, receipt and revocation instructions: docs/design/mobile-handoff.md. No external service is configured by this package.


<a id="d10"></a>
## D10  -  Media that respects the terminal

Keep attachments lightweight and optional. The decision remains useful even when graphics or the media service are unavailable.

![Media that respects the terminal  -  design illustration](../../assets/design/media-pipeline.svg)

### Transfer separately

Store a durable asset locator, hash, verified type, size, author and alt text with the decision. Resolve a fresh authorized HTTPS URL when a user requests the asset. Do not use an expiring URL as the only permanent reference, or automatically fetch every URL in a message.

### Bound the work

Proposed initial limits: PNG/JPEG, 10 MiB input, 16 megapixels, two workers and a two-second render budget. Validate format and dimensions before expensive decoding; cancel on navigation or resize. Cache by hash, viewport and renderer. These are design targets, not measured capabilities.

### Choose the available rendering

Text and alt text come first. Use requested TrueColor half blocks where appropriate and grayscale ASCII for basic terminals. Kitty/Sixel require supported capabilities. Chafa is optional, invoked without a shell and with a timeout. GIF begins as a labeled first-frame preview; video is later.

**Design note:** Skip DCC, yEnc, PAR2 and P2P transport for the first small-file workflow. Detailed data envelope, fallbacks and validation cases: docs/design/media-and-sharing.md.


<a id="d11"></a>
## D11  -  Share the terminal, read-only

The most useful first share is a short terminal example that explains a decision. Start with a local recording, then add a scoped read-only stream if time allows.

![Share the terminal, read-only  -  design illustration](../../assets/design/sharing-pipeline.svg)

### Explicit capture

Let the user choose the terminal session, start sharing, see the audience and elapsed time, and stop. Never share the entire desktop implicitly. Do not forward keyboard input or distribute a write-access token as a viewer link.

### Safe playback and transport

Use asciicast or bounded output/timestamp events. Interpret control sequences in an isolated emulator or vetted renderer, never by writing arbitrary captured escapes to the host terminal. Add viewer authentication, expiry, backpressure, cancellation and an explicit reconnect policy. [S11]

### Practical submission limit

Proposed scope: one publisher, five viewers, a five-minute session and a thirty-minute viewing grant. Test those limits before claiming them. Attach a recording envelope to the decision for asynchronous review. Full GUI WebRTC-to-braille streaming is outside the critical path.

**Design note:** Local playback needs no automatic publication. Consult installed asciinema help during P5; inspect a synthetic recording privately before any upload. Full pipeline and failure checks are in docs/design/media-and-sharing.md.


<a id="d12"></a>
## D12  -  A calm, living phosphor

The brand is tactile and restrained: a thread tool, warm dark surfaces, living green for intent, and a soft violet for durable memory. Halloween character comes from resurrection, not reduced legibility.

![A calm, living phosphor  -  design illustration](../../assets/brand/brand-board.svg)

### Mark and wordmark

The mark links two vertical threads with a continuous loop and two join points. Use the full wordmark for the website and the compact mark for an app icon. Keep at least one join-point diameter of clear space, preserve its proportions, and use the provided dark or light variant. Minimum intended mark size: 20 px.

### Typography and rhythm

Recommend Inter or a system sans for product text, and JetBrains Mono or a system monospace for commands. Vendor font files are not bundled. Use a 4 px spacing base, 8 px control radius, 16 px default body text, 12 px metadata floor, and a 1.5 line-height starting point. Scale headings by context.

### Voice

Plain, purposeful and warm. Say “Save decision,” “Original conversation,” “Reply to this thread,” and “Saved; announcement pending.” Avoid fictional intelligence, haunted error messages, or protocol jargon as mandatory product copy.

**Design note:** Canonical colors and roles live in assets/brand/tokens.json and tokens.css. Palette contrast pairs are computed in the asset manifest; screenshots alone are not an accessibility test.


<a id="d13"></a>
## D13  -  Controls with predictable behavior

Use ordinary controls with clear labels, visible focus, and helpful recovery. Primary touch targets should be at least 44×44 px; compact visual elements can have larger hit areas.

| Control | Interaction | Required behavior |
| --- | --- | --- |
| Primary button | Click / Enter / Space | Lime for the next committing action. Loading state prevents duplicates and retains a text label. |
| Source checkbox | Click / Space | Show selection count; allow 1-12 sources; selected state uses shape/text as well as color. |
| Chat composer | Enter / Shift+Enter | Enter sends; explicit multiline mode supports a newline. Retain unsent text on a failed send. |
| Decision form | Tab / submit / Esc | Title and body labels, source preview, inline validation, focus trap and return focus on close. |
| Thread / reply | Tab / arrows / a | Keep active thread visible; replies preserve its target even if the user navigates during a send. |
| Search | / then typing | Search decision title/body/replies. Show no-results state and a clear/reset action. |
| Handoff | Named destination / send | Display scope; do not share on idle. Provide pending, delivered, failed and revoked states. |
| Disclosure / export | Enter / Space | Sources and wire detail are optional. Export readable text without hidden private media bytes. |

### Focus and feedback

Use a visible two-pixel focus indicator with separation from the control edge. Pair status dots with words. Error copy explains what failed and how to recover; never replace the user's draft with an error message.

### Motion and reading

Keep transitions brief and nonessential, honor reduced motion, and do not autoplay media. Use semantic headings, labels, dialogs and live announcements that do not reread the entire transcript on every update.

**Design note:** Terminal text entry uses its own mode: ordinary letters type while an input is active. Browser shortcuts must not intercept typing or native accessibility commands.


<a id="d14"></a>
## D14  -  Design the moments that fail

Trust depends on truthful state. A resilient experience does not hide failure; it preserves work and makes the next safe action obvious.

| State | What the person sees | System behavior |
| --- | --- | --- |
| Empty archive | Select messages worth keeping | Provide the next step, with no fabricated saved decisions. |
| IRC disconnected | Live room offline; reconnecting | Retain cached context and drafts; show confirmed versus unsent messages. |
| NNTP unavailable | Draft kept; archive unavailable | Queue or explicitly retry. Never call a local cache write a saved article. |
| Uncertain post | Checking whether it was saved | Look up intended Message-ID and validate content before reposting. |
| Saved, announce failed | Decision saved; room update pending | Retain article, retry separate announcement, avoid duplicate posting. |
| Missing parent | Earlier context is not available yet | Keep References and reconcile when parent arrives. |
| Revoked handoff | This handoff has ended | Reject new mapped deliveries; retain the archive and disclose prior provider copies. |
| Unsupported media | Caption / format / open original | Use readable fallback, bounded processing, and accessible controls. |

### Practical defaults

Use explicit account pairing, least necessary thread scope, TLS for remote transports, no secrets in traces, and a configurable source-cache retention policy. Once selected, source snapshots belong to the decision's provenance. Export and deletion behavior must state what remains on external providers.

### Release checks

Verify keyboard and screen-reader paths, focus return, contrast, reduced motion, small screens and NO_COLOR. Test restart, replay, cancellation and partial network failure using independent services as well as local fixtures.

**Design note:** A single personal gateway is the initial boundary. Multi-user authorization, federation moderation and administrative retention are future designs, not implied current features.


<a id="d15"></a>
## D15  -  Deliver the smallest complete proof

The schedule keeps the fragile cross-protocol work ahead of decorative extensions. Exit gates are observable behavior, not counts of files or features.

| Phase | Planning window | Observable exit |
| --- | --- | --- |
| P0 · documentation | 12-14 Nov | All briefs, assets, diagrams and instructions are reviewable; app status is explicit. |
| P1 · foundations | 15-17 Nov | Authenticated independent IRC/NNTP round trip and persistent local operations. |
| P2 · resurrection | 18-20 Nov | Source-preserving decision, idempotent retry, reply lineage, restart and export. |
| P3 · interfaces | 20-23 Nov | Keyboard-complete terminal and responsive browser/phone task. |
| P4 · real handoff | 23-26 Nov | One real paired phone reply returns to the correct thread once. |
| P5 · optional media | 26-28 Nov | Bounded image preview or short read-only terminal example adds value. |
| P6 · evaluation | 28-30 Nov | Independent reader, clean-start repetitions, measured developer tasks. |
| P7 · presentation | 30 Nov-2 Dec | Reproducible demo, honest Kiro evidence and complete submission materials. |

### Measure impact, don't invent it

Ask three to five consenting developers to recover decision rationale from a transcript and from Spindle. Counterbalance order. Record completion, elapsed time, confusion and willingness to reuse. Treat the small sample as exploratory and report its limits.

### Measure engineering

Record installation, cold start, memory, local action latency and reconnect recovery with exact versions, machine and dataset. Do not publish aspirational numbers as results. Keep 3-4 December as buffer and cut P5 first if the core path is not reliable.

**Design note:** Detailed tasks, dependencies, design references and acceptance checks: brief.implement.md. Dates assume one experienced builder and may change with available time.


<a id="d16"></a>
## D16  -  Show how Kiro changed the work

Substantive Kiro use must happen during development. A prepared .kiro folder is useful setup, but it is not a record of a real Kiro contribution.

### Use capabilities with purpose

Use a feature spec to define retry and thread invariants, steering to preserve scope and protocol boundaries, and a hook for a repeatable check that actually saves effort. If a correctness session finds an acknowledgement or replay bug, retain the failing example and verified fix. Use MCP or extra capabilities only when they solve a real need. [S03, S04]

### Keep the record factual

Record the session date, Kiro version/surface, task, relevant spec/hook/steering file, accepted change, validation and lesson. Attribute Codex or Claude contributions accurately. Do not backfill fabricated logs, testimonials, benchmark numbers or screenshots.

### A 150-second story

0-20 s: the repeated-context problem. 20-55 s: live discussion and Resurrect. 55-85 s: original sources and an independent NNTP reader. 85-115 s: real phone reply and terminal return. 115-140 s: the most meaningful Kiro contribution. 140-150 s: who benefits and what was observed.

### Current status

Kiro was not found in the available Applications folder or command paths while preparing this package. No live provider has been configured. The hook is prepared but disabled during documentation work. The application scaffold and all design mockups are unvalidated; no working-demo or Kiro-use claim is made here.

**Design note:** Execution prompts and handoff rules for Kiro, Codex and Claude: brief.instruct.md. Publish the repository/video or submit to Devpost only as a separately authorized action.


<a id="d17"></a>
## D17  -  The package and its sources

This package establishes the design before application implementation continues. The source Markdown is editable; the vectors can be reused in the product and presentation.

### Core documents

brief.concept.md: refined scope, name and language. brief.design.md / .pdf: D01-D17 baseline. brief.implement.md: P0-P7 plan. brief.instruct.md: Kiro/Codex/Claude execution. docs/implementation-status.md: honest current state.

### Reusable assets

assets/brand/: mark, wordmark, light variants, favicon, social card, tokens and palette. assets/design/: architecture, operation lifecycle, website/workspace/terminal/phone mockups, media and sharing diagrams. All are original project vector artwork. Typeface files are not bundled.

### Supporting contracts

docs/starter/protocol-contracts.md provides starter Go interfaces and wire examples. docs/design/mobile-handoff.md gives pairing and provider setup. docs/design/media-and-sharing.md specifies bounded preview and sharing pipelines. Prepared .kiro specs, steering and a disabled hook support the later build.

**Design note:** References were checked during preparation on 12 November 2026. Verify rules, API requirements and installed versions again at their implementation milestones. Existing draft code is not accepted merely because it resembles these mockups.

## Sources

[S01]: https://kiroween.devpost.com/rules
- **S01:** [Kiroween 2026 official rules](https://kiroween.devpost.com/rules)
[S02]: https://kiroween.devpost.com/
- **S02:** [Kiroween submission requirements](https://kiroween.devpost.com/)
[S03]: https://kiro.dev/docs/specs/
- **S03:** [Kiro specs and steering](https://kiro.dev/docs/specs/); [supporting page](https://kiro.dev/docs/steering/)
[S04]: https://kiro.dev/docs/hooks/
- **S04:** [Kiro hook schema and surfaces](https://kiro.dev/docs/hooks/)
[S05]: https://ircv3.net/specs/extensions/message-tags.html
- **S05:** [IRCv3 tags and message identity](https://ircv3.net/specs/extensions/message-tags.html); [supporting page](https://ircv3.net/specs/extensions/message-ids.html)
[S06]: https://ircv3.net/specs/client-tags/reply.html
- **S06:** [IRCv3 reply client tag](https://ircv3.net/specs/client-tags/reply.html)
[S07]: https://www.rfc-editor.org/rfc/rfc3977.html
- **S07:** [NNTP and Netnews article format](https://www.rfc-editor.org/rfc/rfc3977.html); [supporting page](https://www.rfc-editor.org/rfc/rfc5536.html)
[S08]: https://github.com/charmbracelet/bubbletea
- **S08:** [Bubble Tea terminal framework](https://github.com/charmbracelet/bubbletea)
[S09]: https://core.telegram.org/bots/api
- **S09:** [Telegram Bot API and bot behavior](https://core.telegram.org/bots/api); [supporting page](https://core.telegram.org/bots/faq)
[S10]: https://zulip.com/
- **S10:** [Zulip, organized threaded chat](https://zulip.com/)
[S11]: https://docs.asciinema.org/manual/cli/
- **S11:** [Asciinema recording and streaming](https://docs.asciinema.org/manual/cli/); [supporting page](https://docs.asciinema.org/how-it-works/)

## Supporting package

- [Implementation phases](brief.implement.md)
- [Kiro, Codex and Claude instructions](brief.instruct.md)
- [Starter architecture and contracts](../starter/protocol-contracts.md)
- [Mobile handoff setup](../design/mobile-handoff.md)
- [Media and terminal-sharing pipelines](../design/media-and-sharing.md)
- [Asset index](../../assets/README.md)
- [Current implementation status](../implementation-status.md)
