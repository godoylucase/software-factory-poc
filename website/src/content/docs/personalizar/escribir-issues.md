---
title: Escribir issues que la factory entienda
description: Cómo el issue define qué se implementa, cómo se prueba y qué se revisa.
---

Los archivos de tu repo fijan las reglas de siempre. El issue fija lo de esta vez: qué cambiar, dónde probarlo y qué decisiones ya están tomadas. Es la forma más directa de dirigir a la factory, porque el `Implementer` lo usa como pedido y el `Reviewer` como vara para revisar.

## Lo obligatorio

Para que el preflight acepte un issue:

- Tiene la etiqueta `ready-for-agent`.
- Tiene un encabezado `Testing Decisions`, de cualquier nivel, en el cuerpo o en el [Agent Brief](#lo-acordado-en-un-comentario) de sus comentarios.
- No nombra rutas absolutas de tu máquina que estén fuera del repo (por ejemplo `/Users/vos/notas.md`), ni en el cuerpo ni en lo acordado en sus comentarios. Los agentes solo ven el repo, así que el preflight lo rechaza. Una ruta relativa al repo, una dentro del checkout o un enlace a GitHub pasan.

El formulario `Spec para la software factory`, que instala `factory-init` en `.github/ISSUE_TEMPLATE/factory.yml`, arma las secciones por vos. Podés editarlo, mientras conserve `Testing Decisions`.

## Cada sección, para qué sirve

| Sección | Quién la usa | Qué logra |
| --- | --- | --- |
| `Problem Statement` | Los dos | El contexto: qué duele hoy y a quién. |
| `Solution` | Los dos | El cambio, descripto por su comportamiento. |
| `Implementation Decisions` | `Implementer` y `Reviewer` | Lo que ya está decidido y no se reabre. |
| `Testing Decisions` | `Implementer` | Dónde se prueba el cambio. |
| `Out of Scope` | `Implementer` | Lo que este issue no toca. |

### Testing Decisions: dónde se prueba

El `Implementer` trabaja con TDD: escribe un test que falla, lo hace pasar y repite. Los puntos de prueba que nombrás acá (en la jerga, los *seams*) son los únicos donde puede escribir tests. Si necesita otro, con el `AUTONOMY.md` que crea `factory-init` no lo abre por su cuenta: devuelve una pregunta y el `Run` frena hasta que contestes (ver [Cuándo preguntar](/personalizar/arquitectura-y-estandares/#cuándo-preguntar)).

```markdown
## Testing Decisions

- Se prueba por el caso de uso `ExportReport`, con un repositorio en memoria.
  No se prueba el adaptador HTTP en este issue.
- Un test por cada comportamiento de la sección Solution.
```

Eso te da control sobre el estilo de tests: si querés tests de integración con la base real, o solo unitarios, o cuál es la frontera que no se mockea, decilo acá.

### Implementation Decisions: la arquitectura de este cambio

El `Reviewer` recorre cada decisión de esta sección una por una, y cada una tiene que terminar cubierta en el código o como un hallazgo. Es el lugar para dirigir cómo se resuelve este cambio puntual:

```markdown
## Implementation Decisions

- El cálculo del descuento vive en `internal/domain/pricing`, no en el handler.
- Se agrega el puerto `DiscountRepository`; la implementación con SQL va en `infra`.
- No se cambia la forma de la respuesta HTTP actual.
```

Una decisión escrita como algo comprobable se revisa de verdad. «Que quede prolijo» no.

### Cómo escribir los comportamientos

El `Implementer` y el `Reviewer` exigen que cada comportamiento que declara el issue tenga un test que falle si ese comportamiento falta. Un test que pasaría con una implementación vacía no cuenta. Para aprovecharlo:

- Escribí un comportamiento por línea, observable desde afuera: «con el archivo existente, `export` sale con código 1 y muestra su ruta».
- No dejes ambigüedades. Si el issue admite dos lecturas, el `Implementer` pregunta, o, si tu `AUTONOMY.md` lo deja decidir, elige y lo cuenta en el pull request. Si eligió algo que había que preguntar, o no lo contó, el `Reviewer` lo marca como un hallazgo de especificación.
- Usá `Out of Scope` para lo cercano que no querés. El `Implementer` cambia solo lo que pide su ticket.

## Lo acordado en un comentario

Si el triage deja lo acordado en un comentario del issue, no hace falta copiarlo al cuerpo. Lo que la factory reconoce es un encabezado de markdown `Agent Brief`, de cualquier nivel, en una línea propia: nombrarlo en una oración no cuenta.

- Entra el último comentario con ese encabezado y los que le siguen, en orden, hasta la primera pregunta del `Implementer`. Lo comentado antes no entra, así que las opciones descartadas del triage pueden quedar ahí.
- Solo cuentan los comentarios de quien tiene permisos en el repo. Los de otro autor no entran, y el log lo avisa.
- Manda lo más nuevo: una respuesta a una pregunta prevalece sobre lo acordado en el triage, lo acordado prevalece sobre el cuerpo y una nota posterior corrige al Agent Brief.
- Los tres agentes lo reciben en una sección «Acuerdos del triage», y el `Reviewer` lo revisa como parte del issue, acuerdo por acuerdo.

## Un issue completo

```markdown
## Problem Statement

Al exportar un reporte con un archivo de destino que ya existe, `export`
lo sobrescribe sin avisar y se pierde el reporte anterior.

## Solution

`export` rechaza un destino existente, salvo que se pase `--force`.

## Implementation Decisions

- La comprobación vive en el caso de uso `ExportReport`, no en el comando CLI.
- El error es `ErrDestinationExists`, definido en `internal/domain`.
- El código de salida para este error es 1.

## Testing Decisions

- Se prueba por `ExportReport`, con un sistema de archivos en memoria.
- Un test por cada comportamiento:
  - destino existente sin `--force`: devuelve `ErrDestinationExists`;
  - destino existente con `--force`: lo sobrescribe;
  - destino inexistente: lo crea.

## Out of Scope

- Hacer un respaldo del archivo existente.
```

## Un issue grande

Cuando el cambio es grande para una sola pasada, dividilo antes de correr la factory: [Dividir un issue grande](/guias/dividir-un-issue/). El `Implementer` de cada ticket recibe el ticket junto con el issue original, así que las decisiones del issue valen para todos. El `Reviewer` revisa el conjunto contra ese issue, que es el que tiene que cumplir lo obligatorio.
