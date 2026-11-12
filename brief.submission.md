# Spindle - initial Devpost submission

Draft v0.1 | 12 November 2026 | Kiroween 2026 | Proposed category: **Resurrection**

**Current status:** design and execution documents are complete; application implementation is paused. The existing Go code is an unreviewed scaffold. This is an initial submission draft, not a claim of a working entry. Update the story from demonstrated behavior before submitting. The preparation notes after the project story are for the project owner.

## Project overview

**Project name:** Spindle

**Tagline:** Give developer conversations a second life. Turn live IRC into portable NNTP decision threads, then pick them up on your phone.

**Cover headline:** IRC energy. Usenet memory.

**Brand line:** A second life for developer conversations.

**Primary category:** Resurrection

**Category rationale:** Spindle gives Usenet's article-and-thread model a new job: preserving the reasoning behind developer decisions. Live IRC supplies the conversation; NNTP supplies portable, linked articles; a modern phone bridge is intended to carry the same discussion beyond the terminal. The older model becomes useful through a deliberate action called **Resurrect**.

IRC and NNTP still have active users. The category argument is the revival of an overlooked interaction model for a current problem. If the final build's strongest evidence is the terminal-to-phone integration, **Frankenstein** is the alternative: live chat, asynchronous articles, and mobile messaging joined through one thread identity. Choose one primary category for the final entry.

**Cover image:** [cover.devpost.png](assets/submission/cover.devpost.png)

**Image description:** Spindle's green and violet woven thread continues to an amber phone outline on a dark background. The headline reads “IRC energy. Usenet memory.” Below it: “A second life for developer conversations.”

## Project story

### Inspiration

The decision was made in chat. The reason disappeared into the scrollback.

A teammate returns the next morning and asks why a retry works that way, why a migration was delayed, or why an incident workaround still exists. The conversation may be searchable, but someone still has to reconstruct the decision and its context.

Spindle starts with a small audience: engineering teams and open-source maintainers who already spend much of their day in terminals. We want the useful part of a conversation to survive the moment it happened.

Usenet offers a compelling building block: an article has an identity, and replies carry references to the discussion they belong to. Spindle brings that model into a modern developer workflow, alongside the immediacy of IRC.

### What it does

Spindle is being designed as a terminal-first workspace with one defining action: **Resurrect**.

The target workflow is deliberately short:

1. **Talk it through.** Discuss an issue in a live IRC room.
2. **Keep the why.** Select the relevant messages, write the decision in your own words, and publish a private NNTP article with the original context attached.
3. **Pick up the thread.** Send that selected decision to a paired phone chat, add a reply, and return to the same thread in the terminal.

The proposed demo follows a deploy worker that retries after an acknowledgement timeout. The team agrees to reuse an idempotency key. A developer preserves that decision and its sources, then adds “Also test a delayed success receipt” from a phone. The intended result is one continuous discussion with its reasoning intact.

The design includes keyboard navigation, clear pending and confirmed states, readable exports, and an accessible browser companion. Optional media-to-ASCII previews and read-only terminal recordings would keep supporting evidence beside the decision. These are planned capabilities; the final submission will include only those verified in the working build.

### How we are building it

The selected core is **Go with Bubble Tea**. Go fits the project's network adapters, concurrent connections, and straightforward command-line distribution. A browser companion handles onboarding and reading on smaller screens.

One personal gateway coordinates IRCv3, a private NNTP service, a planned SQLite cache and outbox, and the first proposed phone transport, Telegram Bot API. The gateway preserves message identities across these surfaces. A retried save retains its operation ID; an article is shown as saved only after NNTP confirmation or verification. A phone delivery has its own receipt and can fail without erasing a saved decision.

Work completed so far includes the product brief, a 19-page design document, brand assets, interface mockups, protocol contracts, media and handoff designs, a phased implementation plan, and prepared Kiro project configuration. An exploratory Go scaffold exists, but its interoperability and acceptance criteria remain unverified.

### Challenges identified so far

The central challenge is preserving meaning across systems with different ideas of a message. IRC has live messages and server receipts. NNTP has articles and reference chains. A phone provider has its own accounts, chat IDs, and delivery updates.

The design therefore treats identity, acknowledgement, and retries as product behavior. An uncertain network response must not quietly create a duplicate decision. A display name must not become proof of identity. A delayed phone reply must remain attached to its original thread.

Another challenge is restraint. The original idea could grow into a general messenger, file-sharing system, and video platform. The submission plan prioritizes a single useful journey: conversation, decision, continuation. Media features follow only after that journey works reliably.

### Accomplishments we are proud of

We have turned a broad combination of old protocols into a focused product concept with a specific audience and a clear central action.

The design connects the terminal, website, and phone through a consistent visual language: living green for conversation, violet for memory, and amber for continuation. It also specifies the less visible details that determine trust: original sources, preserved drafts, delivery status, keyboard access, and recoverable failures.

These are design accomplishments. End-to-end operation, real mobile delivery, user outcomes, and meaningful Kiro development evidence are still to be demonstrated.

### What we learned

IRC history and durable decisions solve different problems. Keeping a log does not automatically preserve a team's conclusion or make its reasoning easy to reuse.

A useful revival also needs more than a retro appearance. Spindle's strongest idea is applying NNTP's portable article model to something developers do today. The value will come from how naturally people can preserve and continue a discussion.

The planning process also made the evidence requirement concrete: prepared Kiro files describe an intended workflow; real Kiro sessions, accepted changes, and observed checks must show how that workflow helped build the application.

### What's next for Spindle

First, validate the IRC and NNTP round trip against independent servers. Then complete decision saving, source provenance, reply threading, restart recovery, and the terminal interface. After that, implement and verify one opt-in phone handoff with an actual provider account.

We plan to test the core journey with a small group of developers and observe whether they can find the decision, understand its sources, and add a reply without help. Media previews and terminal sharing remain secondary to that result.

The aim is simple: make the next developer's question easier to answer because the previous conversation left something useful behind.

## Kiro use - draft evidence section

**Not yet ready for the final submission.** No executed Kiro session is documented in the current project status. The specs, steering files, and disabled verification hook are prepared inputs. The design package and exploratory scaffold were prepared with Codex; they must not be attributed to Kiro.

Use Kiro for substantive implementation work and replace this section with a factual account. A useful first example is an uncertain NNTP acknowledgement: define the expected behavior in a spec, implement or correct it, exercise the failure, and record what changed.

For each real example, record:

| Evidence | What to capture |
| --- | --- |
| Context | Date, Kiro version and surface, and the concrete development task |
| Spec | Requirement and design decision that shaped the accepted implementation |
| Steering | A persistent instruction and an observed effect on the work |
| Hook | An actual invocation, its output, and the work it automated |
| Result | Accepted code change, meaningful check, observed result, and limitation |

A finished paragraph should explain the problem, which Kiro capability helped, what was accepted or corrected, and how the result was checked. Use additional capabilities only where they contribute to the build. Do not invent sessions, screenshots, time savings, or test results.

## Built with - provisional

**Selected:** Go, Bubble Tea, IRCv3, NNTP, HTML, CSS, JavaScript.

**Planned and subject to verification:** SQLite, Telegram Bot API, Kiro. Add media libraries or other tools only if they are actually used in the submitted application. Kiro must become a demonstrated part of development before this can be an eligible working entry.

## Demo outline - target 2 minutes 40 seconds

This is a recording plan. Capture the working application after the relevant acceptance checks pass; the cover illustration and design mockups are not proof of functionality.

| Time | Show | Point to communicate |
| --- | --- | --- |
| 0:00-0:15 | Spindle cover, then the deploy discussion | A useful decision is easy to lose in a moving conversation. |
| 0:15-0:45 | Select sources and edit a decision in the terminal | The developer chooses what matters and writes the conclusion. |
| 0:45-1:10 | Save, reopen the actual NNTP article, reveal original sources | The decision has durable identity and provenance. |
| 1:10-1:40 | Send the selected thread to a paired phone, reply, return to the terminal | The same discussion continues across devices. |
| 1:40-2:00 | Brief reconnect or retry example | A pending operation recovers without silently duplicating the decision. |
| 2:00-2:25 | A real Kiro spec, accepted change, and check | Show one concrete way Kiro improved the build. |
| 2:25-2:40 | Close on the preserved decision | A second life for developer conversations. |

If a feature is incomplete, remove it from the demonstration and update the story. Never present the local phone simulator as a live provider integration. Optional ASCII or terminal-sharing footage can replace a short segment only if it improves the same story and works reliably.

## Submission preparation - owner notes

### Links and fields to complete

| Field | Current value / next action |
| --- | --- |
| Public GitHub repository | Pending; publish the verified project with setup instructions, an open-source license, and root `.kiro/` material. |
| Working application URL | Pending; provide a functioning judge-accessible entry point and clear terminal installation/run instructions. |
| Public YouTube demo | Pending; record the actual application and keep the video under three minutes. |
| Judge access | Add any test credentials to the private submission field, never this public document. |
| Team and contributions | Add the actual contributors and their roles. |
| Kiro write-up | Replace the evidence plan above with documented usage. |
| Category | Resurrection proposed; reassess against the strongest demonstrated result. |
| Bonus entries | None selected in this draft. |

### Evidence that will strengthen the entry

The five judging criteria are equally weighted at 20%. The following are **Spindle's proposed proof points**, not claims of results or extra competition requirements.

| Criterion | Proof to collect |
| --- | --- |
| Potential Impact | Observe 3-5 target developers completing the journey; report task success, confusion, and candid feedback. |
| Technological Implementation | Show meaningful Kiro use and a verified identity/retry boundary, with the actual change and check. |
| Design | Demonstrate a coherent terminal-to-phone flow, preserved drafts, keyboard access, and understandable failure states. |
| Innovation / Idea | Demonstrate real NNTP portability and deliberate IRC provenance; explain the distinction from ordinary chat history and existing threaded chat tools. |
| Presentation | Tell one clear story in the running product and keep every claim consistent with what judges can inspect. |

### Release checks

- [ ] Complete the applicable acceptance gates in [brief.implement.md](brief.implement.md), including independent protocol interoperability and the real phone round trip.
- [ ] Update this story and the technology tags to match the tested application.
- [ ] Replace planned Kiro evidence with actual usage and observed results.
- [ ] Fill the repository, working-app, video, team, and judge-access fields.
- [ ] Check naming availability, third-party asset permissions, and the project's license before publication.
- [ ] Confirm eligibility and creation dates against the official rules; disclose incorporated pre-existing work.
- [ ] Keep judge access available through the judging period and verify the final entry before the deadline.

**Deadline checked on 12 November 2026:** 4 December 2026 at 14:00 PST, or **23:00 Europe/Stockholm**. The announced judging period ends 29 January 2027. Recheck the official pages before submission.

## Cover package and design references

- [Upload PNG](assets/submission/cover.devpost.png): 1800 x 1200 pixels, 3:2, under Devpost's 5 MB limit.
- [Editable SVG](assets/submission/cover.devpost.svg): vector shapes and live text.
- [Cover PDF](assets/submission/cover.devpost.pdf): one vector page for a presentation or submission packet.
- [Cover notes](assets/submission/README.md): colors, typography, image description, and usage.
- [Full design source](brief.design.md): D01-D03 for product/category, D04-D06 for identity and architecture, D07-D09 for interfaces, D10-D11 for optional media, D12-D14 for brand and accessibility, D16 for evidence.
- [Implementation status](docs/implementation-status.md): authority for what has and has not been demonstrated.

The cover is original brand artwork illustrating the concept. It is not a screenshot, official competition artwork, or evidence that the application has shipped.

## Sources

Checked 12 November 2026.

- [Kiroween official rules](https://kiroween.devpost.com/rules): category definitions, eligibility, judging criteria, dates, and submission requirements.
- [Kiroween submission overview](https://kiroween.devpost.com/): required materials and Kiro write-up guidance.
- [Devpost submission steps](https://help.devpost.com/article/126-know-your-submission-steps): project fields; JPG, PNG, or GIF thumbnail under 5 MB; recommended 3:2 ratio.
