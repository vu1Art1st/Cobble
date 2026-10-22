---
id: node-vm
title: Node VM and JavaScript sandbox triage
tags: [node, javascript, vm, sandbox]
priority: 70
max_chars: 2400
---

# Goal
Use node vm and javascript sandbox triage to produce one decisive, grounded next fact.

# Sequence
1. Record available globals, constructors, and blocked identifiers.
2. Test one context or prototype boundary canary.
3. Escalate only to the required read or command primitive.

# Facts
Emit: [vm], [context], [prototype], [primitive].

# Stop
One decisive fact is grounded, or two passes add no new fact.
