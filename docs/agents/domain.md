# Domain Docs

Engineering skills consume the repository's domain language and durable decisions
before exploring an area.

## Before exploring, read these

- `GLOSSARY.md` at the repository root.
- ADRs under `docs/adr/` that touch the area being changed.

If a file or directory does not exist, continue silently. The domain-modeling skill
creates them lazily when a term or durable trade-off is actually settled.

## Layout

This is a single-context repository: one root glossary and one root ADR directory.

## Vocabulary

Use glossary terms in issue titles, test names, interfaces and specifications. Do not
replace them with synonyms listed under `_Avoid_`. If a needed term is absent, decide
whether it is invented language or a real domain gap before adding it.

Surface any contradiction with an existing ADR explicitly instead of silently
overriding the decision.
