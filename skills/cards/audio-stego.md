---
id: audio-stego
title: Audio and spectrogram triage
tags: [stego, audio, spectrogram]
priority: 68
max_chars: 2400
---

# Goal
Use audio and spectrogram triage to produce one decisive, grounded next fact.

# Sequence
1. Record codec, duration, sample rate, channels, and size mismatch.
2. Inspect metadata and ID3 chunks.
3. Generate one bounded spectrogram projection.

# Facts
Emit: [audio], [metadata], [spectrogram].

# Stop
One decisive fact is grounded, or two passes add no new fact.
