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

- No note text, journal line, transcript content or automatically inserted
  project path.
- No write action. It cannot add a note, save a handoff, sync, attach or detach.
- No second listener. The page is served by the existing dashboard on
  `127.0.0.1`; it does not bind a LAN address.
- No sync protocol, pairing code, account or push notification. A phone on the
  same machine's browser can use it; a phone on the network cannot reach it, by
  design.

The page refreshes every 30 seconds and has a manual refresh button. It is linked
from the dashboard's **Mobile** action. There is no service worker, offline
cache or install manifest; the browser tab is the whole client.

## Why this scope

The card asked for a small read-only view and said to validate demand before
adding a sync protocol. A LAN or cloud companion would need authentication,
transport encryption, a pairing decision and a clear answer for what a lost
phone means; none of that is justified by the current single-machine use. The
loopback page is the useful part without weakening the dashboard's one boundary.

## Privacy

The mobile endpoint is generated from the same inspection the dashboard uses. It
deliberately returns no transcript content and no automatically inserted project
path: a health detail that mentions a path under the project is rewritten to
`<project>`. A detail may still name a preserved conflict or an external store,
because that is the information the viewer needs to fix it; it never includes
transcript text. Handoff text is shown as written, so a path someone typed into a
handoff appears there unchanged. See [`privacy.md`](privacy.md) for the full
boundary.
