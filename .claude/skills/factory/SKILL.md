---
name: factory
description: Corre un Run de la software factory sobre un issue, lo sigue hasta el final y reporta.
argument-hint: <número de issue>
disable-model-invocation: true
---

El HumanEngineer disparó el **Run** del issue `$ARGUMENTS` (si llegaste acá porque escribió `make factory ISSUE=<n>`, es ese `<n>`). Tu parte es lanzarlo, esperar y reportar; lo que pasa adentro lo decide el **Driver**. Entre el aviso de que arrancó y el reporte final, no le escribas.

## 1. Lanzar

Corré `make factory ISSUE=<n>` desde la raíz de este checkout, en segundo plano. Avisá en una línea que arrancó y cerrá el turno: la notificación de fin te despierta. Un **Run** tarda entre 15 y 30 minutos.

## 2. Reportar según cómo terminó

**PR listo.** Leé el **Run Summary**:

```bash
gh issue view <n> --json comments --jq '[.comments[] | select(.body | contains("factory:run-summary"))] | last | .body'
```

Reportá, en pocas líneas: link del PR, tiempo de reloj, y cada Finding de `review_findings` resumido en una oración. Terminá con `/merge-pr <pr>` como paso siguiente.

**Pregunta abierta (`needs-info`).** El mensaje del **Driver** dice en qué issue o sub-issue quedó comentada; en un **Breakdown** pueden ser varios. Verificá contra el código cada premisa, presentá cada pregunta con tu respuesta recomendada y esperá la respuesta, que puede ser un sí o una distinta. Con ella:

1. Publicala y devolvé cada issue preguntado a `ready-for-agent`, como dice [Retomar un Run](../../../docs/agents/software-factory.md#retomar-un-run).
2. Si cambia lo que dice el spec, corregí también el cuerpo de ese issue, para que el **Reviewer** compare contra el spec vigente.
3. Volvé al paso 1.

**Otra causa.** El mensaje del **Driver** dice la causa y qué hacer; el detalle está en [Resume](../../../factory/README.md#resume). Reportá la causa y qué recomendás.
