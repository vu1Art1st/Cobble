---
id: pcap-analysis
title: PCAP protocol triage
tags: [pcap, network, tshark, scapy, forensics]
priority: 85
max_chars: 2600
---

# Goal
Identify protocols, conversations, credentials, transferred files, and suspicious streams.

# Sequence
1. `capinfos` for packet count, capture duration, and size.
2. `tshark -q -z io,phs` for protocol hierarchy.
3. `tshark -q -z conv,tcp` / `conv,udp`; rank by bytes.
4. Extract HTTP objects and DNS summary.
5. For unusual protocols, use a bounded scapy reader that yields only packet counts and representative payload prefixes.

# Resource rules
- Cap output at 256 KB.
- Never load a pcap fully into model context.
- Use display filters before reading payloads.

# Facts
Tag records as `[protocol]`, `[conversation]`, `[credential]`, `[transfer]`, `[dns]`.

# Stop
Top conversations and extracted artifacts are recorded, or no new protocol after one pass.
