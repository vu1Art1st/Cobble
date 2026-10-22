---
id: android-re
title: Android APK triage
tags: [android, apk, mobile, reverse, dex]
priority: 78
max_chars: 2400
---

# Goal
Use android apk triage to produce one decisive, grounded next fact.

# Sequence
1. Record manifest, permissions, exported components, signing, and ABI.
2. Enumerate DEX classes and native libraries; map suspicious package names.
3. Search strings for endpoints, credentials, and flag-like tokens.
4. If a native library appears, route to binary-reverse.

# Facts
Emit: [android], [component], [native-lib], [credential], [endpoint].

# Stop
One decisive fact is grounded, or two passes add no new fact.
