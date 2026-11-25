# 04: Reference docs, glossary and ADR

**What to build:** A reader can learn asyncq from miso's own docs and understands why v0.24.1 is
pinned. The reference matches the shipped API, the glossary names asynq's unit of work without
clashing with the async utility's **Task**, and the ADR records the version trade-off.

**Blocked by:** 03 (docs describe the final API and config surface).

**Status:** done

- [x] `skills/miso/references/asyncq.md` covers bootstrap split, handler registration, JSON helpers, config table, trace envelope and v0.24.1 limitations.
- [x] `skills/miso/SKILL.md` quick reference links the new page.
- [x] Root `AGENTS.md` reference list includes the new page.
- [x] `GLOSSARY.md` defines **Queued task** and distinguishes it from the async utility's **Task**.
- [x] `doc/adr/0002-asynq-v0.24.1-pin.md` records the choice against v0.26.0, the consequences (own redis client, JSON envelope) and the revisit trigger (repo-wide go-redis bump).
- [x] Docs contain no file paths or API names that disagree with the shipped code and spec.