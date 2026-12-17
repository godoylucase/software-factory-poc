---
title: Ajustar modelos, tiempos e intentos
description: Qué efecto tiene cada perilla de factory.json y cuándo tocarla.
---

Los valores que trae `factory.json` sirven para empezar. Esta página explica qué cambia cada uno, para que ajustes según lo que veas en tus `Run`s y no a ciegas. La lista de campos está en la [referencia](/referencia/configuracion/).

La config es una sola por repo: no hay forma de cambiarla para un issue en particular. Una config inválida frena el `Run` con un mensaje que nombra el campo, y `make factory-doctor` la valida antes.

## Si ves esto, tocá aquello

| Lo que ves | Probablemente | Qué tocar |
| --- | --- | --- |
| El `Run` frena con causa `timeout` | El agente necesita más tiempo para tu repo | `roles.<rol>.claude.timeout` |
| El `Run` frena porque el `Gate` sigue en rojo | Intentos insuficientes, o el issue es ambiguo | `attempts.implementation`, o el [issue](/personalizar/escribir-issues/) |
| El `Run` frena con causa `runtime` y habla de un modelo | El nombre del modelo no existe o no tenés acceso | `roles.<rol>.claude.model` |
| Los agentes ignoran una regla de tu proyecto | La regla no les llega o no es verificable | [Arquitectura y estándares](/personalizar/arquitectura-y-estandares/) |
| Tickets en paralelo que se pisan o tests que chocan entre sí | El `Gate` comparte un puerto o una base entre copias | `concurrency.implementers` |
| El agente no entiende por qué falló el `Gate` | Le llega poco log | `gate.failure_log_lines` |
| Los pull requests salen contra otra rama | La rama base | `github.base_branch` |

## Modelo, esfuerzo y tiempo de cada agente

Cada agente se configura aparte, en `roles`:

```json
{
  "roles": {
    "implementer": { "claude": { "model": "claude-opus-5-5", "effort": "medium", "timeout": "60m" } },
    "reviewer": { "claude": { "model": "claude-opus-5-5", "effort": "high", "timeout": "45m" } },
    "pr_writer": { "claude": { "model": "claude-sonnet-5-5", "effort": "medium", "timeout": "15m" } }
  }
}
```

- `model` y `effort` se pasan a `claude` tal cual. Un nombre que la API no reconoce frena el `Run` en el primer intento, sin gastar los que quedan.
- `timeout` se escribe como `45m` o `1h30m`. Cuenta solo la invocación del agente: el `Gate` no entra. Un intento que lo agota falla y consume un intento de la etapa.

Antes de cambiar un modelo, mirá qué gastó cada uno. El `Run Summary`, que queda como comentario en el issue, lista los tokens por agente y por modelo, y `make factory-stats` suma el costo por pull request mergeado entre varios `Run`s.

## Intentos

```json
{
  "attempts": { "implementation": 2, "integration": 2, "review": 2, "pr": 2 }
}
```

Un intento falla cuando el `Gate` da rojo, cuando el agente no devuelve un resultado válido o cuando vence su timeout. El siguiente intento recibe la causa. Cuando se agotan los de una etapa, el `Run` frena.

- `implementation`: el `Implementer` sobre un ticket o un issue.
- `integration`: el `Implementer` resolviendo los conflictos al integrar un ticket, o dejando el `Gate` en verde después del merge.
- `review`: la ronda en que el `Implementer` corrige los hallazgos.
- `pr`: el `PRWriter`.

Más intentos dan más oportunidades de arreglar un `Gate` rojo, pero también más gasto en un issue que no va a salir. Si un issue frena una y otra vez en la misma etapa, suele rendir más afinar el issue o el `Gate` que subir este número.

## Paralelismo

`concurrency.implementers` (3 por defecto) es cuántos tickets de un issue dividido corren a la vez. Cada ticket tiene su propia copia de trabajo y corre su propio `Gate` ahí. Si tu `Gate` usa un puerto fijo, una base de datos compartida o un directorio fuera del repo, dos copias van a pisarse: bajalo a `1`. La integración, en cambio, siempre es de a un ticket.

## Cuántos agentes revisan

```json
{
  "review": { "single_agent_max_lines": 400 }
}
```

`review.single_agent_max_lines` (400 por defecto) es hasta cuántas líneas cambiadas, agregadas más borradas, revisa el `Reviewer` solo, en dos pasadas: primero los estándares y después el issue. Por encima, lanza un subagente por eje, cada uno con su propio contexto, lo que cuesta más pero reparte un diff grande. Los archivos binarios no suman líneas. Con `0`, el review usa siempre los dos subagentes.

## Cuánto log recibe el agente

`gate.failure_log_lines` (80 en el template) son las líneas finales del log del `Gate` que le llegan al agente cuando falla. Un `Gate` que imprime mucho puede necesitar más. El `Gate` está mejor si falla con un mensaje corto y claro que si el agente tiene que buscar en un log enorme.

## La rama base y los archivos de contexto

- `github.base_branch`: la rama de la que sale cada `Run` y contra la que se abre el pull request. Por defecto, `main`.
- `context_pointers`: los archivos de contexto de los agentes. Ver [Arquitectura y estándares](/personalizar/arquitectura-y-estandares/).

## El runtime

`FACTORY_RUNTIME` elige la herramienta que ejecuta a los agentes. Hoy el único valor es `claude`. El ejecutable se declara en `runtimes.claude.executable`; sirve para apuntar a una ruta concreta de `claude`.
