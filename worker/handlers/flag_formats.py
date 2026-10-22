"""Shared flag format discovery.

The challenge description is authoritative when it explicitly states a format.
Without an explicit rule, the worker still surfaces both known contest
defaults (`flag{...}` and `poa::...`) as evidence candidates.
"""

from __future__ import annotations

import re

BRACE_FLAG_RE = re.compile(r"(?:flag|FLAG|ctf|CTF)\{[^}\n]{1,200}\}")
POA_FLAG_RE = re.compile(r"poa(?:::|\uff1a\uff1a)[A-Za-z0-9][A-Za-z0-9_.:/+=-]{0,199}", re.IGNORECASE)


def find_flags(text: str) -> list[str]:
    """Return known-format flag-shaped values in input order, de-duplicated."""
    found = BRACE_FLAG_RE.findall(text) + POA_FLAG_RE.findall(text)
    return list(dict.fromkeys(found))
