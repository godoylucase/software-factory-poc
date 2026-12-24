---
name: merge-pr
description: Lleva un PR hasta main sin consultas intermedias (conflictos, CI, squash y verificación).
argument-hint: <número de PR> [--force]
disable-model-invocation: true
---

Este comando es la autorización del HumanEngineer para todo lo que sigue sobre el PR de `$ARGUMENTS`: relanzar su CI, mergear `main` en su rama, pushear esa rama y mergearlo con squash. Con `--force`, además, para mergearlo sin CI en verde (ver [Modo forzado](#modo-forzado)). Hacelo de corrido, sin pedirle confirmación entre un paso y otro, y reportale al terminar o al frenar.

**Frenar** es dejar el PR sin mergear y decirle qué pasó y qué decisión o acción le toca.

Trabajá cada checkout en un worktree temporal dentro del scratchpad y borralo al terminar o al frenar.

## 1. Estado

```bash
gh pr view <n> --json state,isDraft,mergeable,headRefName
```

Si está en borrador o cerrado, frená. Si `mergeable` es `UNKNOWN`, GitHub todavía lo está calculando: volvé a consultar.

## 2. Conflictos

Con `mergeable: CONFLICTING`, hacé `git fetch`, mergeá `origin/main` en la rama del PR y resolvé. Verificá con los comandos de «Después de un merge» de [`AGENTS.md`](../../../AGENTS.md), commiteá y pusheá.

Si resolver obliga a elegir entre dos comportamientos distintos, frená y mostrá las dos opciones.

## 3. CI

Con `--force`, seguí el [Modo forzado](#modo-forzado) en lugar de este paso.

Leé la cabeza actual del PR (`gh pr view <n> --json headRefOid`) y esperá el resultado **de ese SHA** con `gh pr checks <n> --watch` en segundo plano. Justo después de un push los checks pueden no haber aparecido: esperá a que existan.

- **Todo verde:** seguí.
- **Algo falla:** relanzá una vez con `gh run rerun <run-id> --failed` y anotá qué falló para el reporte.
- **Falla de nuevo:** frená con el nombre del check y su error, y ofrecé `/merge-pr <n> --force`.
- **El CI no corre** (no aparece ningún check, queda encolado, o los jobs fallan en segundos sin steps): frená con el motivo, que suele estar en la anotación del check run (por ejemplo facturación), y ofrecé `/merge-pr <n> --force`.

### Modo forzado

La verificación local reemplaza al CI: sin esperar sus checks, corré cada target de `make` que usan los jobs de [`ci.yml`](../../../.github/workflows/ci.yml) sobre la cabeza del PR mergeada con `origin/main`, sin pushear ese merge.

- **Todos pasan:** seguí con el paso 4, con el SHA de la cabeza del PR.
- **Alguno falla:** corrélo una segunda vez. Si vuelve a fallar, frená: el código está roto y `--force` no lo cubre.

En el reporte decí primero que se mergeó sin CI en verde, qué mostraba el CI y qué corriste en local.

## 4. Merge

Llegás acá con el resultado de cada check o target del paso 3 ya leído y en verde: el merge va en un comando propio, nunca encadenado a la verificación. Pasá el SHA completo que verificaste:

```bash
gh pr merge <n> --squash --admin --match-head-commit <sha>
```

`main` exige una review aprobatoria y GitHub no deja que el HumanEngineer apruebe los PRs que salen con su propio usuario. `--admin` saltea esa exigencia: la aprobación es que él haya corrido este comando. No saltea el paso 3, así que nunca lo uses para mergear algo que ese paso mandó a frenar.

## 5. Verificar `main`

Hacé `git fetch origin main` y, sobre ese `origin/main`, corré los comandos de «Después de un merge» de `AGENTS.md`. Si fallan, reportalo primero, con la salida.

## 6. Reportar

En pocas líneas: commit en `main`, resultado de la verificación, lo que hayas tenido que arreglar o relanzar en el camino, y qué queda abierto (PRs e issues `ready-for-agent`).
