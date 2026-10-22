---
id: windows-binary
title: Windows PE triage
tags: [windows, pe, reverse, malware]
priority: 76
max_chars: 2400
---

# Goal
Use windows pe triage to produce one decisive, grounded next fact.

# Sequence
1. Record PE headers, sections, imports/exports, and resources.
2. Search ASCII/Unicode strings for paths, commands, URLs, mutexes.
3. Group suspicious APIs by process, network, registry, crypto, injection capability.
4. Analyze one API-referencing function at a time.

# Facts
Emit: [pe], [import], [api], [capability].

# Stop
One decisive fact is grounded, or two passes add no new fact.
