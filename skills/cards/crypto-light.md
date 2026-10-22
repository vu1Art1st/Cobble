---
id: crypto-light
title: Lightweight crypto and encoding
tags: [crypto, rsa, xor, encoding, math]
priority: 70
max_chars: 2400
---

# Goal
Recognize encoding, weak parameters, and small-key crypto before attempting custom cryptanalysis.

# Sequence
1. Detect base64/base32/hex/URL encoding using bounded decoders.
2. For RSA, extract n/e/factors where present; test small primes once.
3. For XOR, record repeated key length and top printable candidates.
4. For AES modes, record IV/key location and whether ECB block repeats.

# Resource rules
- No dictionary larger than 64 KB.
- No unbounded factorization; use gmpy2 small-prime tests only.

# Stop
One reversible representation is found, or two transformations produce no candidate.
