---
id: rsa-attacks
title: RSA parameter triage
tags: [crypto, rsa, modulus]
priority: 74
max_chars: 2400
---

# Goal
Use rsa parameter triage to produce one decisive, grounded next fact.

# Sequence
1. Record n, e, ciphertext size, and encoding.
2. Test small primes, shared factors, repeated nonces, and close-prime signatures once each.
3. Use fixed iteration and memory limits.

# Facts
Emit: [rsa], [modulus], [weakness], [candidate].

# Stop
One decisive fact is grounded, or two passes add no new fact.
