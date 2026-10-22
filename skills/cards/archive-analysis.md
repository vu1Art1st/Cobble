---
id: archive-analysis
title: Archive and embedded file analysis
tags: [archive, zip, tar, binwalk, forensics]
priority: 75
max_chars: 2200
---

# Goal
Safely enumerate and extract archive layers without path traversal or unbounded expansion.

# Sequence
1. List members and record compressed/uncompressed size.
2. Reject absolute paths, `..`, device paths, and members that expand beyond quota.
3. Extract into a per-challenge directory with no execute bit.
4. Run `file` on extracted members and repeat at most three layers.
5. For firmware, use binwalk signature scan before any extraction.

# Facts
Tag as `[archive]`, `[member]`, `[embedded]`, `[mimetype]`, `[quota]`.

# Stop
No new member type after one layer, or extraction quota is hit.
