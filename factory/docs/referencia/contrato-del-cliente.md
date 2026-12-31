# Contrato del cliente

Un cliente es el repo sobre el que corre el **Driver**: el que tiene los issues, la rama base y el **Gate**. El **Driver** da por hecho todo lo de esta lista y no lo configura. La regla del contrato ([ADR «Contrato del cliente»](../adr/0003-client-contract.md)) es que **todo requisito obligatorio tiene un chequeo y, si es un archivo del cliente, también un template**: [`factory-doctor`](instalar.md#comprobar-el-contrato) lo comprueba en el checkout y el [preflight](preflight.md#preflight), en la base del **Run**, así que un requisito que falta frena el **Run** antes de invocar un modelo.

Un cliente nuevo recorre estos pasos:

1. Desde el repo de origen, `make -C factory deploy TO=<ruta absoluta del cliente>` copia `factory/` (ver [Instalar y actualizar](instalar.md#instalar-y-actualizar)).
2. En el cliente, `make -f factory/factory.mk factory-init` crea los archivos que faltan (ver [Crear los archivos del cliente](instalar.md#crear-los-archivos-del-cliente)).
3. Completa cada `TODO(factory):` y pega las líneas que le indicó `factory-init`.
4. `make factory-doctor` lista todo lo que falta, con su arreglo, hasta terminar con `factory-doctor: OK` (ver [Comprobar el contrato](instalar.md#comprobar-el-contrato)).
5. Con los archivos commiteados en la rama base, corre `make factory ISSUE=<n>`.

Para actualizar la factory, repite los pasos 1 y 4. Un test de la factory ([`contract_test.go`](../../contract_test.go)) hace este recorrido en un repo vacío, con `gh` y `claude` falsos, y comprueba que `factory-doctor` nombra cada requisito de esta lista cuando falta.

**En el repo**

- **Un `Makefile` en la raíz que incluye [`factory.mk`](../../factory.mk)** con una línea, sin copiar recetas:

  ```make
  include factory/factory.mk
  ```

  `factory.mk` trae `make factory`, que recibe el issue en `ISSUE` y corre el **Driver** con `-issue`, `-repo` (la raíz del repo cliente) y `-config` (`factory.json` de la raíz). Sin `ISSUE`, o con un valor que no es un número de issue, falla con el mensaje de uso sin lanzar el **Driver**. Incluido al principio del `Makefile`, no cambia su target por defecto, y sus recetas corren con `/bin/sh`, no con el `SHELL` del cliente. Como el **Driver** corre desde el código fuente (`go run ./cmd/factory`), hace falta en la máquina el toolchain de Go que pide `go.mod`, aunque el cliente use otro lenguaje; si falta, `make factory` lo dice.
- **Un target `factory-gate`** en ese `Makefile`: es el **Gate** del ticket, y el cliente decide qué corre adentro, por ejemplo `factory-gate: check test-integration`. El **Driver** corre `make factory-gate` en cada worktree (después de cada **Attempt** del **Implementer**, después del merge de un ticket de un **Breakdown** y como **Gate** final del PR) y solo mira el exit code: un `factory-gate` que da verde sin verificar nada deja pasar cualquier cambio. `factory-doctor` comprueba que el `Makefile` incluya `factory.mk` y defina `factory-gate`, sin correrlo; el preflight lo corre sobre la base, así que tiene que existir y estar en verde ahí. El **Run Summary** y el PR nombran `factory-gate`; el target interno que falló se ve en su log.
- **La config del Driver**, versionada en el repo (por convención, `factory.json` en la raíz del repo cliente: es el valor por defecto de `-config`). Parte del template [`templates/factory.json`](../../templates/factory.json), que crea `factory-init`; los campos están en [Config](#config). `factory-doctor` y el preflight comprueban que sea válida.
- **Los context pointers de `context_pointers`** (por defecto `AGENTS.md`, `CODING_STANDARDS.md` y `GLOSSARY.md`), como rutas relativas a la raíz. Cada **Brief** los nombra en ese orden, con `AGENTS.md` siempre primero. Los **Roles** leen ahí las convenciones y los comandos de calidad del proyecto, y el **Implementer** decide con los estándares que apuntan lo que el spec no fija. [`factory-doctor`](instalar.md#comprobar-el-contrato) comprueba que existan en el checkout y el [preflight](preflight.md#preflight), en la base del **Run**.
- **`AUTONOMY.md` en la raíz**, la **Autonomy Policy** del cliente: qué decide solo un **Atomic Agent** durante un **Run** y qué le pregunta al HumanEngineer. Va siempre en la raíz, sin campo de config para moverla, y es un requisito propio, aparte de `context_pointers`: hace falta aunque la lista no la nombre. Parte del template [`templates/AUTONOMY.md`](../../templates/AUTONOMY.md), que crea `factory-init` listo para usar, sin nada por completar; el cliente lo ajusta a su gusto. Las reglas fijas de la factory (los efectos laterales prohibidos y elegir entre dos comportamientos que se contradicen) no se aflojan desde ahí. [`factory-doctor`](instalar.md#comprobar-el-contrato) comprueba que exista en el checkout y el [preflight](preflight.md#preflight), en la base del **Run**; el arreglo es correr `factory-init` y commitearlo en la rama base. Ninguno de los dos revisa su contenido.
- **`CLAUDE.md` que importa `AGENTS.md`**, con una línea `@AGENTS.md`: así el runtime `claude` carga `AGENTS.md` en cada **Atomic Agent**.
- **`.factory/` ignorada por git.** Ahí van los worktrees del **Run**, el **Breakdown** local y la auditoría de cada **Attempt**; sin ignorarla, quedan como cambios sin versionar del checkout.
- **Ningún `TODO(factory):` pendiente** en los archivos del cliente fuera de `factory/`: es la marca de lo que un template deja por completar. Citada como código (`` `TODO(factory):` ``), por ejemplo en una guía del cliente, no está pendiente.
- **Opcional, para el runtime `claude`: un `.mcp.json` en la raíz** con los servidores MCP de los **Atomic Agents**, en el formato de `claude` (un objeto con un objeto `mcpServers`). Es la única forma de darles MCP: los **Atomic Agents** corren [aislados de la configuración personal](runtime.md#claude), así que sin este archivo corren sin ningún servidor MCP. Cada servidor suma contexto, y tokens, a cada invocación de cada **Role** y de cada subagente: declará solo los que necesitan. No lleva template. Si existe, [`factory-doctor`](instalar.md#comprobar-el-contrato) y el [preflight](preflight.md#preflight) comprueban que `claude` lo pueda leer ([ADR «Los Atomic Agents corren aislados de la configuración personal»](../adr/0006-isolated-atomic-agents.md)).

**En GitHub**

- **La rama base de `github.base_branch`** (por defecto `main`) en `origin`. El **Driver** crea la rama del **Run** desde `origin/<base>`, calcula el punto fijo del review contra `origin/<base>` y abre el PR contra `<base>`. El remoto se llama `origin`, y eso no se configura. `factory-doctor` comprueba que existan `origin` y `origin/<base>`.
- **Las etiquetas `ready-for-agent` y `needs-info`.** El preflight exige `ready-for-agent` en el issue; un ticket solo entra en la frontera con ella. El **Driver** la cambia por `needs-info` cuando un **Implementer** devuelve `open_question`. [`factory-doctor`](instalar.md#comprobar-el-contrato) comprueba que existan las dos.
- **Una sección *Testing Decisions* en el issue**: un encabezado de markdown con ese texto, de cualquier nivel, en el cuerpo del issue o en sus [acuerdos del triage](resume.md#acuerdos-del-triage) (el comentario con el encabezado «Agent Brief» y los que le siguen). El preflight rechaza el issue sin ella.

**Si usa Breakdown**

- **La regla de `/to-tickets`.** El skill `/to-tickets` publica los tickets por su cuenta; con la factory no tiene que publicar nada, sino escribir el **Breakdown** en `.factory/issue-<n>/tickets.json` según [`driver/tickets.schema.json`](../../driver/tickets.schema.json) (ver [Breakdown](implementacion.md#breakdown)). La regla está en [`docs/to-tickets.md`](../to-tickets.md) y el `AGENTS.md` del cliente la enlaza (`factory/docs/to-tickets.md`), sin copiarla: es lo que lee quien corre `/to-tickets`, y así la regla se actualiza con la factory. `factory-doctor` y el preflight exigen el enlace aunque el cliente todavía no use **Breakdown**, porque cualquier issue puede pedirlo.

**En la máquina de quien corre el Run**

- **`gh` autenticado** contra el repo de `github.repo`. `factory-doctor` y el preflight corren `gh auth status`.
- **El CLI de cada runtime** de `runtimes` (hoy `claude`), en el ejecutable que declara la config, y un adapter de la factory para cada uno. `factory-doctor` y el preflight comprueban las dos cosas.
- **El plugin `mattpocock-skills`** en ese runtime. Los prompts de los **Roles** invocan sus skills por nombre: `mattpocock-skills:tdd` (**Implementer**), `mattpocock-skills:code-review` (**Reviewer**) y `mattpocock-skills:pr` (**PR Writer**). La factory se probó con la versión `1.3.1`. [`factory-doctor`](instalar.md#comprobar-el-contrato) y el [preflight](preflight.md#preflight) comprueban que esté activo; con otra versión solo avisan. Se sigue instalando en el `claude` de quien corre el **Run**, aunque los **Atomic Agents** no cargan sus plugins: el adapter les pasa solo este, desde donde está instalado (ver [`claude`](runtime.md#claude)).
- **Una identidad de git** (`user.name` y `user.email`) en el checkout: los commits del **Run** salen con ella. `factory-doctor` y el preflight comprueban que exista.

**Sugerencias, sin chequeo**

No son parte del contrato: el **Driver** termina con el PR listo para review, antes del merge, así que no las necesita. Cada cliente las decide en los ajustes de su repo en GitHub.

- **Estrategia de merge:** solo squash, con el título y el cuerpo del PR como mensaje. El título del PR sale en Conventional Commits; los commits intermedios del **Run** (`Refs #<ticket>`) no.
- **Borrar la rama al mergear,** para que no queden colgadas la rama del **Run** ni las de sus tickets.

# Config

La config del **Driver** es del repo cliente: va versionada en `factory.json`, en su raíz. `make factory` se la pasa con `-config`, y sin ese flag el **Driver** busca `factory.json` en el directorio en el que corre. El **Driver** la carga y valida al arrancar, y una config inválida frena el **Run** con un mensaje que nombra el campo.

La factory trae el template [`templates/factory.json`](../../templates/factory.json) como punto de partida para un cliente nuevo: `factory-init` lo copia y el cliente completa `github.repo`. Los tests de la factory validan el template completado y nunca leen la config de un cliente.

| Campo | Qué declara |
| --- | --- |
| `github.executable`, `github.repo` | El ejecutable de `gh` y el repo (`owner/name`) del adapter real de GitHub. |
| `github.base_branch` | La rama base del **Run** en `origin`: de ahí sale la rama del **Run**, contra ella se calcula el punto fijo del review y se abre el PR. Si falta, es `main`. |
| `context_pointers` | Las rutas, relativas a la raíz del repo, que nombra cada **Brief** en este orden, para los tres **Roles**. Tiene que empezar con `AGENTS.md`. Si falta, son `AGENTS.md`, `CODING_STANDARDS.md` y `GLOSSARY.md`. |
| `runtimes.<runtime>.executable` | El ejecutable de cada runtime. Una ruta sin `/` se busca en el `PATH`. Los tests apuntan acá a un `claude` falso. |
| `roles.<role>.<runtime>` | `model`, `effort` y `timeout` (duración de Go, como `45m`) de cada **Role** (`implementer`, `reviewer`, `pr_writer`) en cada runtime declarado. |
| `concurrency.implementers` | Cuántos tickets de un **Breakdown** corren a la vez, contando las correcciones de su integración. Al menos 1; si falta, son 3. La integración tiene un solo carril. |
| `review.single_agent_max_lines` | Hasta cuántas líneas cambiadas desde el punto fijo (agregadas más borradas de `git diff --numstat`; un archivo binario no suma) revisa el **Reviewer** solo, sin subagentes, en modo `un agente`. Por encima, revisa en modo `dos ejes`. El límite es inclusivo. Si falta, son 400; `0` es siempre `dos ejes`. No puede ser negativo. Ver [Stage de review](review.md#stage-de-review). |
| `attempts.<stage>` | **Attempts** de cada **Stage** (`implementation`, `integration`, `review`, `pr`). Si falta, son 2. Al menos 1. Los de `integration` son los del **Implementer** de un ticket para resolver los conflictos del merge de la rama del **Run** o dejar su **Gate** en verde después del merge. |
| `gate.failure_log_lines` | Cuántas líneas del final del log de `make factory-gate` en rojo viajan en la falla. |

Lo que corre el **Gate** no está en la config: es el target `factory-gate` del `Makefile` del cliente. Una config que todavía tiene `gate.targets` frena con un mensaje que muestra la regla de `factory-gate` que reemplaza a esa lista (por ejemplo, `factory-gate: check test-integration`); se la agrega al `Makefile` y se borra `gate.targets` de la config.
