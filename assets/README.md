# Spindle design assets

Original vector artwork prepared for the Spindle design baseline, 12 November 2026. Mockups illustrate intended behavior, not a validated application. Open index.html for the visual gallery.

## Identity and website assets

| Asset | Use |
| --- | --- |
| brand/spindle-mark.svg | Living-green mark on a dark surface |
| brand/spindle-mark-ink.svg | Ink mark for a light surface |
| brand/spindle-logo.svg | Full wordmark on a dark surface |
| brand/spindle-logo-ink.svg | Full wordmark on a light surface |
| brand/favicon.svg | Compact app/site icon |
| brand/social-card.svg | 1200×630 project/presentation preview, to edit before publication |
| brand/brand-board.svg | Palette, identity and typography direction |
| brand/tokens.json | Canonical color, type, spacing and contrast data |
| brand/tokens.css | CSS custom properties for later UI implementation |

Keep mark proportions, clear space of at least one join-point diameter, and a minimum intended size of 20 px. Do not stretch it or recolor its status meaning. Original project vector artwork may be reused in this project's product and presentation; a final repository license is selected in P1. Name availability is not cleared.

## Experience and architecture

| Asset | Design reference |
| --- | --- |
| design/architecture.svg | D04: personal gateway, independent protocols, cache/outbox |
| design/lifecycle.svg | D06: reservation, posting, confirmation and delivery |
| design/ui-terminal.svg | D07: terminal workspace and modes |
| design/ui-workspace.svg | D08: live chat and preserved decision |
| design/ui-website.svg | D08A: website introduction and action hierarchy |
| design/ui-phone.svg | D09: selected scope, reply, receipt and ending handoff |
| design/media-pipeline.svg | D10: authorization, bounds, rendering and fallback |
| design/sharing-pipeline.svg | D11: explicit read-only terminal sharing |

These are scalable SVGs with editable text and shapes. Inter/system sans and JetBrains Mono/system mono are the recommended product families; vendor font files are not bundled. The PDF embeds its document fonts. SVG rendering can use a local fallback, so verify line wrapping when placing artwork into another tool.

## Color roles and calculated contrast

| Role | Hex | Intended use |
| --- | --- | --- |
| Ink | #0E171A | Main dark background |
| Surface | #141F22 | Panels |
| Raised | #22302C | Raised surfaces and selected cards |
| Border | #2B393A | Quiet structural separators, not the sole focus cue |
| Bone | #E8EEE5 | Main text |
| Muted | #A0AEAA | Secondary text |
| Living green | #C3F58A | Primary action, selection and positive state |
| Memory violet | #C8B8EE | Archive identity and thread accents |
| Warm amber | #F0BD89 | Pending/retry or caution state |

Calculated sRGB contrast ratios: body text on Ink 15.39:1; Muted on Ink 7.90:1; Ink on the green primary button 14.49:1; violet on Ink 9.99:1. These selected pairs exceed WCAG AA text contrast thresholds, but they do not certify the full interface. Check actual controls, focus, error messages, and every changed pairing during P3. Never rely on color alone.

Base spacing is 4 px; control radius 8 px; body target 16 px; metadata floor 12 px; primary hit targets at least 44×44 px; focus indicator 2 px with separation. The visual mockups are illustrative, not pixel-perfect implementations of all size requirements.
