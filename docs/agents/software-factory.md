# Software factory

Cómo llevar un issue `ready-for-agent` a un PR con los skills de Matt Pocock. Los skills manejan la corrida y este repo aporta las reglas que ellos no conocen: los seams acordados, las convenciones de `AGENTS.md` y el vocabulario de `GLOSSARY.md`.

```
/factory <n>        preflight: etiqueta, config del worktree, tests en verde
      │
/to-tickets <n>     desglose en tracer bullets ─► Lucas aprueba ─► sub-issues del #n
      │
/implement-spec <n> último paso de Lucas ─► el hook inyecta las reglas de AGENTS.md
      │             frontera de tickets
      │               ├─ factory-implementer (worktree propio, tdd) × ticket listo
      │               └─ factory-merger ─► rama de integración ─► push, PR draft ─► nueva frontera
      │
      ├─ code-review    Standards (AGENTS.md, glosario, ADRs, smells) ‖ Spec (issue)
      ├─ factory-implementer: corrige todo lo del review
      └─ pr             cuerpo del PR ─► push ─► PR listo para review
                                                  └─ Lucas revisa y mergea
```

## Quién dispara qué

`to-tickets` e `implement-spec` tienen `disable-model-invocation: true`: solo corren si una persona escribe su comando. Por eso la corrida tiene tres comandos de Lucas (`/factory`, `/to-tickets`, `/implement-spec`). El tercero puede viajar dentro del mensaje que aprueba el desglose, como `/mattpocock-skills:implement-spec <n>`: ahí el modelo sí puede llamarlo con el Skill tool, y la aprobación pasa a ser el último paso. Con Claude Code 2.1.319 la forma corta dentro de un mensaje se rechaza. Los skills que se invocan dentro de la corrida (`tdd`, `code-review`, `pr`, `domain-modeling`, `codebase-design`, `diagnosing-bugs`, `research`) los llaman los agentes.

## Cómo llegan las reglas a la corrida

`implement-spec` es de Matt Pocock y se usa sin copiarlo ni editarlo. Las reglas de la corrida viven en `AGENTS.md`, entre los marcadores `factory-run:start` y `factory-run:end`, que es el único lugar donde se editan. Llegan por dos caminos:

1. **Carga del proyecto.** `CLAUDE.md` importa `AGENTS.md`, así la carga no depende de que no exista un `CLAUDE.md` en una carpeta superior.
2. **Hook al invocar el skill.** `.claude/hooks/inject-factory-rules.sh`, registrado en `.claude/settings.json`, las inyecta cuando Lucas escribe el comando (`UserPromptExpansion`) y cuando el modelo llama al Skill tool (`PreToolUse`). Si no puede leerlas o superan los 10.000 caracteres, bloquea la invocación.

El hook muestra `Factory run rules injected from AGENTS.md`. El aviso `Reglas de la factory cargadas` indica que el modelo vio las reglas, por cualquiera de los dos caminos. Con los hooks deshabilitados queda solo el primero.

Para probar el hook: `bash .claude/hooks/inject-factory-rules_test.sh`.

**Checkout principal al día.** La app de escritorio (Claude Code 2.1.330) lanza las sesiones de un worktree con `--project-config-root` apuntando al checkout principal. Por eso lee `.claude/settings.json`, los hooks y los subagentes de ese checkout y no los del worktree. El paso 2 de `/factory` compara las dos copias y para si difieren. La solución es `git pull --ff-only` en el checkout principal.

| Paso | Skill | Qué hace en este repo | Gate |
| --- | --- | --- | --- |
| Preflight | `/factory` | Controla que el issue tenga `ready-for-agent`, verifica `.claude/` en worktrees y corre `go test -race ./...` (si ya existe `go.mod`). | Tests en verde |
| Desglose | `/to-tickets` | Tracer bullets con el vocabulario de `GLOSSARY.md`, publicados como sub-issues con dependencias nativas. | Lucas aprueba el desglose |
| Exploración | `research` (opcional) | Notas de APIs externas (adaptadores de `Store`, brokers, testcontainers) en `.factory/issue-<n>/research/`. | — |
| Ticket | `tdd` en `factory-implementer` | Red → green en los seams del issue (`gofmt -l .`, `go vet ./...`, `go test -race ./...` y, si toca `e2e/`, `go test -race -tags e2e ./e2e/...`). Si falta un dato, devuelve una Open question y el ticket pasa a `needs-info`. | Tests y lint del ticket |
| Merge | `factory-merger` | Mergea el ticket en la rama de integración y corre `gofmt -l .`, `go vet ./...`, `go test -race ./...` (y `e2e/` si existe). Si algo falla, usa `diagnosing-bugs`. | Suite en verde |
| Review | `code-review` | Standards contra `AGENTS.md`, `GLOSSARY.md` y `docs/adr/`, y Spec contra el issue. | Hallazgos corregidos |
| PR | `pr` | Cuerpo con Summary, Evidence y Merge Danger. | Lucas revisa y mergea |

## Modelos

| Rol | Modelo | Effort |
| --- | --- | --- |
| `factory-implementer` | `claude-opus-5-5` | `medium` |
| `factory-merger` | `claude-sonnet-5-5` | `medium` |
| Orquestador, explorador y reviewers | El de la sesión | El de la sesión |

El implementer decide cómo escribir el código y qué dato no puede completar. El merger integra y corre tests, y un bug del ticket vuelve al implementer. Se cambian en el frontmatter de `.claude/agents/`; los IDs completos evitan que un alias pase solo a otra versión.

## Reglas que la factory agrega a los skills

- **Seams ya acordados.** `tdd` pide confirmar los seams antes de escribir tests. En un issue de este repo vienen en *Testing Decisions*, así que esa confirmación ya está dada. Un seam nuevo sí hay que preguntarlo, por el mismo camino que un dato faltante.
- **Datos faltantes sin inferencia.** Si falta una decisión de contrato o dos tickets se contradicen, el implementer devuelve la pregunta, queda comentada en el ticket con etiqueta `needs-info` y la corrida sigue con lo que no depende de él. Lucas responde, vuelve a poner `ready-for-agent` y retoma con `/implement-spec <n>`.
- **Rama de integración.** Es la rama del worktree donde se corre `/implement-spec`. Cada ticket se trabaja en su propio worktree, en una rama que sale de la de integración.
