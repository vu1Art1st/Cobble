---
id: flag-grounding
title: Candidate flag extraction and grounding
tags: [flag, grounding, submit]
priority: 95
max_chars: 1800
---

# Goal
Separate literal evidence from model guesses.

# Rules
1. Candidate must be a printable token with a plausible prefix or explicit challenge-declared format.
2. Candidate must occur literally in stored tool output, extracted file line, or platform detail.
3. Record source line, byte offset, file, and tool run id.
4. Deduplicate by exact string; do not submit variants together.
5. Before submission, check `enable_submit_flag` and that this challenge has not already succeeded.

# Rejection
- No source span.
- Candidate appears only in model reasoning.
- Natural-language sentence inside braces.
- Same candidate was already rejected by the platform.

# Output
One `submit` intent at most, with grounding trace attached.
