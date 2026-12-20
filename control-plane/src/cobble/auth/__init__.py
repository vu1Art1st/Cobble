"""Cobble BFF security domain: local users, revocable sessions and the gateway.

Authentication, user accounts and sessions belong to the workbench BFF, not to
Cobble core. Core keeps the single writer role for Agent facts; the BFF only
gates access to its own API and the same-origin core proxy.
"""
