---
id: ctf-triage
title: CTF first-pass triage
tags: [ctf, triage, recon, first]
priority: 100
max_chars: 2200
---

# Goal
Classify the challenge and choose one narrow next action. Do not start broad scanning.

# Required observations
1. Challenge title, official tag, description, and score.
2. Attachment inventory: filename, extension, MIME, size, hash.
3. File signature and archive type.
4. Whether the challenge exposes a target host/port.
5. Whether `enable_submit_flag` is true.

# Minimal sequence
- `file` and hash every attachment.
- If archive: list members without extraction; extract only into the challenge directory.
- If ELF/PE: use `binary-reverse`.
- If pcap: use `pcap-analysis`.
- If web target is explicitly authorized: use `web-logic`.
- If no attachment: infer from title/tags and request a focused fact-gathering tool.

# Stop / switch
- Two consecutive observations add no new class or version fact: switch skill.
- Attachment path fails path validation: record failure, do not retry with altered separators.
- No submit permission: park the challenge, never call submit.

# Output facts
Emit type tags: `[type]`, `[version]`, `[surface]`, `[target]`, `[limit]`.
