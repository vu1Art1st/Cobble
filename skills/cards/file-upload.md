---
id: file-upload
title: File upload validation triage
tags: [web, upload, content-type]
priority: 68
max_chars: 2400
---

# Goal
Use file upload validation triage to produce one decisive, grounded next fact.

# Sequence
1. Upload a harmless file and record stored path and response.
2. Test extension, MIME, magic, and size validation independently.
3. Avoid persistent webshells unless required and authorized.

# Facts
Emit: [endpoint], [validation], [stored-path], [content-type].

# Stop
One decisive fact is grounded, or two passes add no new fact.
