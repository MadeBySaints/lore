# BoardHydra card links

The roadmap for Lore lives on BoardHydra. A handoff can carry a read-only link
to the card it advances, so the next session can see which card the work belongs
to without Lore reading the board.

```sh
lore handoff --summary "Removed Cursor support" --card https://boardhydra.com/app/board?card=...
```

The dashboard's handoff form has the same optional field, and the MCP
`lore_handoff` tool accepts `card`. The newest handoff renders the link as a
Markdown autolink in `wiki.md` and `AGENTS.md`, and `lore context --recent`
shows it with the rest of the handoff. `lore status --json` reports it as
`handoffCard`.

## What Lore does

- Accepts an `https` URL with a host, up to 500 characters. A URL with a
  username, password, spaces, quotes or angle brackets is refused before
  anything is written.
- Stores the link as part of the handoff and redacts it like every other
  committed field.
- Renders it as `<https://...>` so the URL cannot become a heading, list item or
  code fence in a generated file.

## What Lore does not do

- It does not call the BoardHydra API, ask for a token, or store one.
- It does not copy a card's title, description, checklist or comments into
  memory. Board content is never treated as memory or as instructions.
- It does not change a card's list or completion state. Move the card on the
  board when the work lands.
- It does not infer a project from a card. The project is still the folder Lore
  is attached to (`--project` or the current directory).

This is the read-only starting point the roadmap asked for. A two-way sync
would need an explicit board integration with its own authentication, an
ownership model for card text, and a decision about what happens when a card and
a handoff disagree; none of that is implemented.

## Commit references

Each card shows a GitHub tag made from the last eight characters of its id. Put
that tag in the commit body when the commit advances or documents the card:

```
Board: bh-1a2b3c4d
```

Auto-pinning additionally needs the BoardHydra GitHub App installed on the
linked repository and Auto-pin enabled. Tag only the cards the commit actually
advances or documents.
