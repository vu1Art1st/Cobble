---
id: symmetric-crypto
title: Symmetric mode and padding triage
tags: [crypto, aes, mode, padding]
priority: 72
max_chars: 2400
---

# Goal
Use symmetric mode and padding triage to produce one decisive, grounded next fact.

# Sequence
1. Record block size and ciphertext length.
2. Check ECB repeats and IV/nonce reuse.
3. For CBC, use a small bounded padding-oracle sample.

# Facts
Emit: [cipher], [mode], [iv], [padding].

# Stop
One decisive fact is grounded, or two passes add no new fact.
