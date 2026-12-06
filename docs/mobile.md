# Read-only mobile view

`lore desktop` serves a small mobile-sized page on the same loopback origin at
`/mobile`. It shows the active project's name, health, latest handoff and counts
so the resuming view is readable on a phone-sized browser without opening the
full dashboard.

## What it shows

- the project's display name, health level and actionable health details,
- the latest handoff: summary, next step, avoid note, open questions and the
  BoardHydra card link,
- session and note counts, version and last sync time.

## What it does not show or do

- No note text, journal line, transcript content or project root.
- No write action. It cannot add a note, save a handoff, sync, attach or detach.
- No second listener. The page is served by the existing dashboard on
  `127.0.0.1`; it does not bind a LAN address.
- No sync protocol, pairing code, account or push notification. A phone on the
  same machine's browser can use it; a phone on the network cannot reach it, by
  design.

The page refreshes every 30 seconds and has a manual refresh button. It is linked
from the dashboard's **Mobile** action. The manifest lets a browser add it to a
home screen, but there is no service worker and no offline cache.

## Why this scope

The card asked for a small read-only view and said to validate demand before
adding a sync protocol. A LAN or cloud companion would need authentication,
transport encryption, a pairing decision and a clear answer for what a lost
phone means; none of that is justified by the current single-machine use. The
loopback page is the useful part without weakening the dashboard's one boundary.

## Privacy

The mobile endpoint is generated from the same inspection the dashboard uses. It
deliberately returns no transcript content and no project root. A health detail
may name an unreadable store or a preserved conflict, because that is the
information the viewer needs to fix it; it never includes transcript text. See
[`privacy.md`](privacy.md) for the full boundary.
