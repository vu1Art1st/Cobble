---
id: dotnet-re
title: .NET assembly triage
tags: [dotnet, csharp, assembly, reverse]
priority: 76
max_chars: 2400
---

# Goal
Use .net assembly triage to produce one decisive, grounded next fact.

# Sequence
1. Record CLR metadata, module references, entry point, and resources.
2. Search Unicode strings for URLs, credentials, and commands.
3. Identify packing or obfuscated resources.
4. Decompile only named suspicious methods.

# Facts
Emit: [dotnet], [entrypoint], [method], [resource].

# Stop
One decisive fact is grounded, or two passes add no new fact.
