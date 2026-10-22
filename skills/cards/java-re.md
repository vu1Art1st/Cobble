---
id: java-re
title: Java/JAR artifact triage
tags: [java, jar, reverse, class]
priority: 74
max_chars: 2400
---

# Goal
Use java/jar artifact triage to produce one decisive, grounded next fact.

# Sequence
1. List manifest, package tree, signatures, resources, nested archives.
2. Search strings for endpoints, reflection targets, and commands.
3. Decompile at most the entry class and three keyword-matched classes.

# Facts
Emit: [java], [manifest], [class], [resource].

# Stop
One decisive fact is grounded, or two passes add no new fact.
