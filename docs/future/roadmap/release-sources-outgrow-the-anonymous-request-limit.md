---
title: release sources outgrow the anonymous request limit
state: inbox
created: 2026-12-29
tags: [enhancement]
log:
  - stamp: 2026-12-29
    note: worked out the day zrok was added to a feed that polls every five minutes; see "zrok adopted" in docs/journal/2026-12-29.md
---

Each release source asks GitHub once a poll without a token, and GitHub allows an address 60 such requests an hour. Say that ceiling in [docs/current/feed.md](../../current/feed.md), with what a poll that reaches it looks like. Then decide whether a feed that has a token should spend it on release requests.

## why

At twelve polls an hour, five release sources use all 60 and leave nothing for anything else at that address. A source refused for the rate fails that poll and keeps its last good build, so the cost is a late build and a poll that reports failure. Nothing in the feed's guide warns of it.

## the open question

Release sources ask anonymously on purpose, so that an expired token stops CI builds alone. A token raises the limit to 5,000 an hour. Sending it on release requests, and asking again without it when GitHub rejects the token, would keep that property. A longer interval between polls is the answer that needs no code.
