---
title: CI, GitHub y el merge
description: Qué corre antes del pull request, qué corre después y qué ajustes de GitHub conviene tener.
---

El `Run` termina cuando el pull request queda listo para review. No espera a tu CI ni lo reintenta, y el merge es tuyo. Por eso importa decidir qué corre antes del pull request y qué corre después.

## Dónde poner cada check

| Dónde | Para qué sirve | Ejemplos |
| --- | --- | --- |
| `factory-gate` | Lo que el agente puede corregir solo, con el log a la vista. Corre muchas veces y tiene que ser rápido. | Formato, lint, tipos, tests unitarios, reglas de arquitectura |
| Tu CI | Lo lento, lo que necesita otro entorno o lo que no hace falta para que el agente avance. Corre una vez por pull request. | Matriz de versiones, pruebas de punta a punta, armado de imágenes, escaneo de seguridad |
| Vos, en el review | Lo que requiere criterio humano. | Si el cambio es el que querías, el riesgo del merge |

La regla práctica: que el CI llame a los mismos targets de `make` que el `Gate`, y que sume lo que no entra en él. Así no hay dos versiones de «qué significa que el código está bien».

```yaml
name: ci

on:
  pull_request:
  push:
    branches: [main]

jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      # Acá va la preparación de tu stack: la versión de Go, Node o Python.
      - name: Gate
        run: make factory-gate
      # Un target tuyo, que no forma parte de factory-gate porque tarda.
      - name: Pruebas lentas
        run: make test-e2e
```

El pull request lo abre `gh` con tu sesión, primero como borrador, así que tu CI lo ve como cualquier otro pull request abierto con tu usuario.

:::caution
La factory no mira el resultado del CI. Un pull request con el CI en rojo igual queda listo para review. Antes de mergear, confirmá que está en verde. Si falla, corregís vos en la rama del `Run` (`factory/issue-<n>`) o abrís otro issue.
:::

## Qué corre antes y qué corre después

La factory no tiene ganchos: no hay un lugar para registrar un script «antes del `Run`» ni «después del pull request».

- **Antes del pull request**, todo lo que quieras verificar va como prerrequisito de `factory-gate`. Es el único lugar donde corre código tuyo dentro del `Run`.
- **Después del pull request**, lo hace tu CI (Actions) y lo que configures en GitHub.
- **Cuando termina el `Run`**, `make factory` sale con código 0 solo si el pull request quedó listo. Para avisarte o encadenar algo:

  ```bash
  make factory ISSUE=42 && echo "Listo el pull request del issue 42"
  ```

## Etiquetas

La factory usa dos: `ready-for-agent`, que marca un issue como listo para correr, y `needs-info`, que pone cuando el agente te hace una pregunta. Tienen que existir en el repo (`make factory-doctor` lo comprueba), y sus nombres no se configuran. Si tu repo ya usa otro flujo de etiquetas, sumá estas dos sin cambiar las demás.

## Ramas y permisos

- El `Run` trabaja en la rama `factory/issue-<n>`, que sale de la rama base y se pushea a `origin`. Si tenés una regla de GitHub que limita crear o pushear ramas por patrón, permití `factory/*`.
- Los tickets de un issue dividido se integran en esa misma rama. Las ramas de cada ticket quedan solo en tu máquina.
- `gh` tiene que tener permiso para crear issues, comentarios y pull requests en el repo de `github.repo`.

## Título y merge del pull request

El `PRWriter` escribe el título en formato Conventional Commits: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore` o `revert`, con un alcance entre paréntesis opcional y un `!` para cambios que rompen. El formato no se configura. Si tu repo valida los títulos, tiene que aceptar ese.

Estas dos configuraciones de GitHub combinan bien con la factory. La factory no las exige ni las comprueba:

- **Merge con squash**, usando el título y el cuerpo del pull request como mensaje. Los commits intermedios del `Run` (`Refs #<ticket>`) no siguen Conventional Commits, y el squash los deja afuera de tu historia.
- **Borrar la rama al mergear**, para que no queden colgadas las ramas de los `Run`.

Si querés que el CI sea obligatorio, activalo como check requerido de tu rama base. Es un ajuste de GitHub, y a la factory no le cambia nada, porque ella termina antes del merge.

## Después del merge

Un despliegue, un release o una notificación son parte de tu pipeline, no de la factory. Un trabajo de CI que corre en `push` a la rama base funciona igual que con cualquier otro merge.
