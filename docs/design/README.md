# Design package map

The documentation baseline comes before application implementation. Start with the [design PDF](../briefs/brief.design.pdf) and [editable brief](../briefs/brief.design.md), followed by the [implementation plan](../briefs/brief.implement.md) and [working instructions](../briefs/brief.instruct.md). Existing application code is an unreviewed scaffold; see docs/implementation-status.md.

| Requested item | Delivered location |
| --- | --- |
| Refined concept, three names, language and category recommendation | brief.concept.md; design D01-D03 |
| Starter architecture and implementation for unified IRC + NNTP | Design D04-D06; docs/starter/protocol-contracts.md |
| Media-to-ASCII / screen-share pipeline | Design D10-D11; docs/design/media-and-sharing.md; pipeline SVGs |
| Mobile handoff bridge setup | Design D09; docs/design/mobile-handoff.md |
| Brand palette, theme, website controls | Design D08/D08A/D12-D14; assets/brand/; assets/design/ui-*.svg |
| Full design PDF and editable source | brief.design.pdf; brief.design.md |
| Phased implementation with design references | brief.implement.md, P0-P7 |
| Kiro, Codex and Claude execution instructions | brief.instruct.md; prepared .kiro/ configuration |

All mockups use fictional conversation content. Proposed limits and UI states are design requirements, not measured or implemented capabilities. The starter Go interfaces are illustrative contracts, not a complete standalone implementation.

The packaged copy preserves the same folder structure so Markdown references, SVG gallery links, and supporting documents remain usable together. The original source brief is retained in docs/archive/brief.concept.original.md.
