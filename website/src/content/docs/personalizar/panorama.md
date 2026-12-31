---
title: Qué podés personalizar
description: El mapa de lo que cambia de un repo a otro, y lo que la factory no deja cambiar.
---

La factory es la misma en todos los repos. Lo que cambia es lo que le das: los agentes no conocen tu proyecto, así que lo leen de tus archivos, y lo que cuenta como «bien hecho» lo decide un comando de tu `Makefile`.

Esta sección cubre cómo se adapta la factory a un repo. Si todavía no la instalaste, empezá por [Instalar en tu repo](/empezar/instalar/).

## El mapa

| Querés que… | Lo configurás en | Lo lee | Guía |
| --- | --- | --- | --- |
| Un cambio avance solo si pasan tus checks | El target `factory-gate` de tu `Makefile` | El `Driver`, después de cada intento | [Definir el Gate](/personalizar/factory-gate/) |
| El código siga tu arquitectura y tu estilo | `AGENTS.md`, `CODING_STANDARDS.md` y `context_pointers` | `Implementer`, `Reviewer` y `PRWriter` | [Arquitectura y estándares](/personalizar/arquitectura-y-estandares/) |
| El `Implementer` decida solo lo que vos dejás, y te pregunte el resto | `AUTONOMY.md` | `Implementer` y `Reviewer` | [Cuándo preguntar](/personalizar/arquitectura-y-estandares/#cuándo-preguntar) |
| Los agentes usen el vocabulario de tu dominio | `GLOSSARY.md` | Los tres agentes | [Arquitectura y estándares](/personalizar/arquitectura-y-estandares/) |
| Un issue se implemente y se pruebe como querés | Las secciones del issue | `Implementer` y `Reviewer` | [Escribir issues](/personalizar/escribir-issues/) |
| Cambiar el costo, la velocidad o la paciencia | `factory.json` | El `Driver` | [Ajustar la config](/personalizar/ajustar-config/) |
| Algo corra después del pull request | Tu CI y los ajustes del repo en GitHub | GitHub | [CI, GitHub y el merge](/personalizar/ci-y-github/) |

## Cómo llega tu contexto a los agentes

Cada agente arranca sin memoria, en una copia limpia de tu repo. Lo que sabe de tu proyecto sale de tres cosas:

1. **El `Brief`**, el mensaje con el que el `Driver` lo invoca: el ticket, el issue, las preguntas del `Implementer` con tus respuestas, el intento y la lista de archivos de contexto. Al `Implementer` y al `Reviewer` les nombra además `AUTONOMY.md`, y al `Reviewer` y a la corrección del review les trae las decisiones que el `Implementer` ya tomó sin preguntar.
2. **Los archivos de contexto** (`context_pointers`). El `Brief` los nombra en orden, con `AGENTS.md` siempre primero, y el prompt de cada agente le manda leerlos antes de trabajar.
3. **`CLAUDE.md`**, que importa `AGENTS.md` con la línea `@AGENTS.md`, para que `claude` lo cargue solo.

Los agentes leen esos archivos en su copia de trabajo, que es la rama del `Run`. Un cambio en tus estándares llega a un `Run` ya empezado solo si lo llevás a esa rama.

## Qué puede hacer cada agente

Esto define qué checks pueden correr por su cuenta:

| Agente | Edita archivos | Puede ejecutar |
| --- | --- | --- |
| `Implementer` | Sí | `make <target>`, `git` de solo lectura |
| `Reviewer` | No | `git` de solo lectura |
| `PRWriter` | No | `git` de solo lectura |

Ninguno puede commitear, pushear ni usar `gh`: eso lo hace el `Driver`. De tu stack, el `Implementer` solo puede ejecutar targets de `make`: un `npm test` o un `go test ./...` suelto no corre, tiene que estar detrás de un target. El `Reviewer` y el `PRWriter` no ejecutan nada de tu stack. Leen el código, y el `Gate` lo corre el `Driver`.

## Lo que no se personaliza

La factory no tiene ganchos ni archivos para reemplazar su comportamiento. Esto es fijo:

- Los prompts de los tres agentes y el formato de lo que devuelven.
- Los permisos de cada agente.
- Que el `Reviewer` haga una sola ronda y que todos sus hallazgos se corrijan.
- Que el `Implementer` nunca haga lo que tiene prohibido y que pregunte siempre si dos comportamientos pedidos se contradicen, diga lo que diga tu `AUTONOMY.md`.
- Que las decisiones que el `Implementer` toma sin preguntar queden en el pull request.
- El orden de las etapas y el formato del cuerpo del pull request.
- El formato del título del pull request, que siempre es Conventional Commits.
- Los nombres de las etiquetas `ready-for-agent` y `needs-info`, y el remoto `origin`.

Tampoco hay un paso de preparación ni uno de cierre que corra tus propios scripts. Lo que quieras que se ejecute antes del pull request va dentro de `factory-gate`, y lo que quieras después va en tu CI.

:::note
No edites `factory/` en tu repo: cada actualización la reemplaza entera. Si necesitás que la factory se comporte distinto, el cambio va al repo de origen y llega con la próxima actualización.
:::

## Comprobar que tu configuración llega

Después de personalizar, tres comprobaciones, de la más barata a la más completa:

1. `make factory-gate` en tu rama principal tiene que terminar en verde. El preflight lo corre antes de empezar y frena si da rojo.
2. `make factory-doctor` tiene que terminar con `factory-doctor: OK`. Verifica que existan los archivos de contexto y `AUTONOMY.md`, que el `Makefile` defina `factory-gate` y que no quede ningún `TODO(factory):`.
3. Corré un issue chico y mirá qué recibió el agente. Cada intento guarda su `Brief` en `.factory/issue-<n>/attempts/resume-0/`. En un `Direct Run`, el del `Implementer` es `implementation-1/brief.md`; el del `Reviewer`, `review-reviewer-1/brief.md`. Ahí ves la lista de archivos de contexto que le llegó.

Para saber si el agente los leyó, mirá `events.jsonl` en la misma carpeta, que registra cada herramienta que usó.
