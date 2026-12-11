# Domain Docs

How the engineering skills should consume this repo's domain documentation when exploring the codebase.

## Before exploring, read these

This repo has a single context, the software factory, and its domain docs live inside `factory/`, not at the repo root: they ship to every client together with the code.

- **`factory/GLOSSARY.md`**: the factory's vocabulary.
- **`factory/docs/adr/`**: read ADRs that touch the area you're about to work in.

`website/` no tiene vocabulario propio: al escribir o editar sus páginas, usá los términos de `factory/GLOSSARY.md` y evitá los sinónimos que marca como «Evitar».

There is no `GLOSSARY.md` or `docs/adr/` at the repo root. Don't create them: new terms go to `factory/GLOSSARY.md` and new ADRs to `factory/docs/adr/`, numbered after the last one there.

## File structure

```
/
├── AGENTS.md                ← this repo as the factory's own client (not distributed)
├── docs/agents/             ← skill configuration (not distributed)
├── website/                 ← user docs site (not distributed)
└── factory/                 ← everything a client receives with `make deploy`
    ├── GLOSSARY.md
    ├── docs/adr/
    └── ...
```

## Use the glossary's vocabulary

When your output names a domain concept (in an issue title, a refactor proposal, a hypothesis, a test name), use the term as defined in `factory/GLOSSARY.md`. Don't drift to synonyms the glossary explicitly avoids.

If the concept you need isn't in the glossary yet, that's a signal: either you're inventing language the project doesn't use (reconsider) or there's a real gap (note it for `/domain-modeling`).

## Flag ADR conflicts

If your output contradicts an existing ADR, surface it explicitly rather than silently overriding:

> _Contradicts ADR-0002 (factory boundary), but worth reopening because…_
