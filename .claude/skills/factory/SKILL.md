---
name: factory
description: Preflight de la software factory para un issue (etiqueta, config del worktree, tests) y guía de los pasos siguientes con los skills de Matt Pocock. Usar con /factory <número de issue>.
---

El diseño está en `docs/agents/software-factory.md`. Este skill solo prepara la corrida; la corrida la manejan `/to-tickets` e `/implement-spec`, que dispara Lucas.

1. `gh issue view <n> --json title,labels`: tiene que tener `ready-for-agent`. Si no, recomendá `/triage <n>` y pará.
2. Si estás en un worktree, la app de escritorio lee los hooks y los subagentes del checkout principal (la primera ruta de `git worktree list`) y no del worktree. Corré `diff -r <checkout principal>/.claude/<x> .claude/<x>` para `settings.json`, `hooks` y `agents`. Si alguno difiere o falta, pará y pedile a Lucas `git -C <checkout principal> pull --ff-only`, porque sin eso el hook de `implement-spec` no inyecta las reglas.
3. Si existe `go.mod`, `go test -race ./...` tiene que pasar. Si no, pará y mostrá el fallo.
4. Creá `.factory/issue-<n>/`.
5. Solo si te invocaron con `/factory` (una corrida de `implement-spec` usa los pasos 1 a 4), decile a Lucas los dos comandos siguientes y qué va a pasar en cada uno:
   - `/to-tickets <n>`: propone el desglose y él lo aprueba. Se publica como sub-issues del #n con `ready-for-agent`.
   - `/implement-spec <n>`: su último paso. La corrida llega sola hasta el PR listo para review, según las reglas de `AGENTS.md`. El merge es suyo. Puede ahorrarse este comando incluyendo `/mattpocock-skills:implement-spec <n>`, con el prefijo, en el mensaje que aprueba el desglose.
