---
id: pdf-office
title: PDF and office artifact triage
tags: [forensics, pdf, office, document]
priority: 68
max_chars: 2400
---

# Goal
Use pdf and office artifact triage to produce one decisive, grounded next fact.

# Sequence
1. Record producer, creator, revision, and object count.
2. Decompress only selected streams.
3. Search extracted text and XML for URLs, credentials, and flags.

# Facts
Emit: [document], [metadata], [object], [macro].

# Stop
One decisive fact is grounded, or two passes add no new fact.
