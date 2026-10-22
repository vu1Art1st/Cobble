---
id: cloud-k8s
title: Cloud/Kubernetes challenge triage
tags: [cloud, kubernetes, container]
priority: 72
max_chars: 2400
---

# Goal
Use cloud/kubernetes challenge triage to produce one decisive, grounded next fact.

# Sequence
1. Record provided URL, API groups, namespaces, and service-account hints.
2. Use only the challenge endpoint; never access cloud metadata.
3. Test one authorized resource read or pod interaction.

# Facts
Emit: [cloud], [kubernetes], [namespace], [authz].

# Stop
One decisive fact is grounded, or two passes add no new fact.
