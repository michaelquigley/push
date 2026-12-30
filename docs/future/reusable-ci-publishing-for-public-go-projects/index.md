---
title: reusable CI publishing for public Go projects
state: inbox
created: 2026-12-22
tags: [feature]
---

Once Ranger is feeding a depot, compare its workflow with push's and mega's. Give a public Go project one pinned reference to push for the publishing steps they share. Keep the project's tests, build prerequisites, smoke checks and release notes in the project.

Start at the [archive](../../../ci/archive.sh). Keep the rules for which refs supply an artifact, how reruns replace it and how the same bytes reach a draft release in one place. Extract the draft handling from [push's workflow](../../../.github/workflows/ci.yaml) so each project can use the same checks for an existing release or a failed lookup. Prove a project can adopt it without changing its test command or losing a check between packaging and upload.
