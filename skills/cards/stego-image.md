---
id: stego-image
title: Image steganography triage
tags: [stego, image, png, jpeg]
priority: 72
max_chars: 2400
---

# Goal
Use image steganography triage to produce one decisive, grounded next fact.

# Sequence
1. Record dimensions, format, metadata, and expected/actual size mismatch.
2. Inspect trailing bytes and PNG chunks.
3. Only then inspect low-bit planes or palette anomalies.

# Facts
Emit: [image], [metadata], [chunk], [lsb].

# Stop
One decisive fact is grounded, or two passes add no new fact.
