# factory

> **Documentación:** [godoylucase.github.io/software-factory-poc/](https://godoylucase.github.io/software-factory-poc/). Es la guía para usar la factory en un proyecto, de la instalación al primer PR. Este README es el manual completo del **Driver**.

La software factory lleva un issue `ready-for-agent` hasta un PR listo para review. Un **Driver** determinista, escrito en Go, maneja el **Run** de punta a punta y solo invoca un modelo para lo que ningún código puede resolver: implementar, revisar y escribir el PR. Cada invocación es un **Atomic Agent**, con un **Role**, un **Brief** de entrada y un **Report** de salida que el **Driver** valida contra un schema. Lo que decide si un cambio sirve no es el modelo, sino el **Gate**: el target `factory-gate` del `Makefile` del proyecto.

Este directorio es la factory entera: se copia tal cual en `factory/` de cada repo que la usa, su cliente, y no lee nada de afuera ([ADR «Frontera de la factory»](docs/adr/0002-factory-boundary.md)). La versión instalada está en [`VERSION`](VERSION).

- [Cómo funciona](#cómo-funciona)
- [Empezar](#empezar)
- [Comandos](#comandos)
- [Cuando un Run frena](#cuando-un-run-frena)
- [Qué hay en este directorio](#qué-hay-en-este-directorio)
- [Referencia](#referencia)

## Cómo funciona

```
issue ready-for-agent
        │
        ▼
   Preflight ─────────── contrato del cliente y Gate en verde sobre la base
        │
        ├── Direct Run ── Implementer ─► Gate ─► commit en factory/issue-<n> ─► PR en draft
        │
        └── Breakdown ─── publica los tickets como sub-issues
                          └─► Implementers en paralelo ─► Gate ─► integración de a uno ─► PR en draft
        │
        ▼
   Review ──── Reviewer ─► Findings en el PR ─► una ronda de correcciones del Implementer ─► Gate
        │
        ▼
   PR ──────── PR Writer ─► Gate final ─► PR listo para review
```

1. **[Preflight](#preflight).** Antes de crear ramas o invocar un modelo, el **Driver** comprueba el entorno, el issue (la etiqueta `ready-for-agent` y una sección *Testing Decisions*) y, sobre la base del **Run**, el [Contrato del cliente](#contrato-del-cliente) y el **Gate** en verde. Si algo falla, frena sin tocar nada.
2. **Implementación.** Un issue sin **Breakdown** corre como **Direct Run**: su único ticket es el propio issue. Un issue con **Breakdown** (escrito por `/to-tickets` en `.factory/issue-<n>/tickets.json`) se publica como sub-issues, que se implementan en paralelo y se integran de a uno en la rama del **Run**. Ver [Stage de implementación de un Direct Run](#stage-de-implementación-de-un-direct-run) y [Breakdown](#breakdown).
3. **[Review](#stage-de-review).** El **Reviewer** revisa el diff contra los estándares del proyecto y contra el issue. El **Driver** publica sus **Findings** en el PR y el **Implementer** los corrige en una sola ronda.
4. **[PR](#stage-de-pr).** El **PR Writer** escribe el título y el cuerpo, el **Driver** corre el **Gate** final y, en verde, marca el PR listo para review. El merge lo hace una persona.

Después de cada **Attempt** de un **Atomic Agent** corre el **Gate**. Un **Attempt** que falla (**Gate** en rojo, **Report** fuera de schema, timeout, efecto lateral prohibido) se repite hasta agotar los **Attempts** del **Stage**; agotados, el **Run** frena con la causa y qué hacer. El **Driver** no guarda estado propio: lo recalcula desde GitHub y desde sus commits en la rama del **Run**, así que volver a correr el mismo comando es un [**Resume**](#resume) que retoma donde quedó. Lo que pasó en cada **Attempt** queda para auditar en [`.factory/`](#factory), y el [**Dashboard**](#dashboard) lo muestra mientras corre.

El diseño está en el [ADR «Factory v2»](docs/adr/0001-deterministic-driver-and-atomic-agents.md) y el vocabulario, en [`GLOSSARY.md`](GLOSSARY.md).

## Empezar

Hace falta, en la máquina de quien corre el **Run**:

- Go, en la versión que pide [`go.mod`](go.mod), aunque el proyecto use otro lenguaje: el **Driver** corre desde el código fuente.
- [`gh`](https://cli.github.com/) autenticado contra el repo.
- [`claude`](https://docs.claude.com/en/docs/claude-code) con el plugin `mattpocock-skills` activo.
- Una identidad de git (`user.name` y `user.email`).

Para sumar la factory a un repo:

1. **Copiarla.** Desde el repo que tiene la versión que querés llevar, `make -C factory deploy TO=<ruta absoluta del cliente>` instala o actualiza `factory/` en el cliente, sin commitear ([Instalar y actualizar](#instalar-y-actualizar)).
2. **Crear los archivos del cliente.** En la raíz del cliente, `make -f factory/factory.mk factory-init` crea desde [`templates/`](templates/) lo que falta: `Makefile`, `factory.json`, `AGENTS.md`, `CODING_STANDARDS.md`, `GLOSSARY.md`, `CLAUDE.md`, `.gitignore` y un formulario de issue ([Crear los archivos del cliente](#crear-los-archivos-del-cliente)).
3. **Completarlos.** Cada `TODO(factory):`, sobre todo qué corre `factory-gate` en el `Makefile` y el repo de GitHub en `factory.json` ([Config](#config)), más las líneas que `factory-init` pidió pegar en archivos que ya existían.
4. **Comprobar el contrato.** `make factory-doctor` lista cada falla con su arreglo, hasta terminar con `factory-doctor: OK` ([Comprobar el contrato](#comprobar-el-contrato)).
5. **Commitear en la rama base** y correr el primer **Run** sobre un issue con `ready-for-agent` y una sección *Testing Decisions*:

   ```bash
   make factory ISSUE=<n>
   ```

El exit code es 0 solo cuando el PR queda listo para review. Para actualizar la factory después, se repiten los pasos 1 y 4.

## Comandos

Todos se corren desde la raíz del cliente y vienen de [`factory.mk`](factory.mk), que su `Makefile` incluye.

| Comando | Qué hace |
| --- | --- |
| `make factory ISSUE=<n>` | Corre un **Run** sobre el issue `<n>`, o lo retoma si ya empezó ([Uso](#uso)). |
| `make factory-dashboard` | Abre el **Dashboard**, una página local que sigue los **Runs** de todos los worktrees. Solo lee ([Dashboard](#dashboard)). |
| `make factory-stats [SINCE=<AAAA-MM-DD>]` | Cuántos **Runs** terminaron sin **Interventions** y cuántos tokens cuesta cada PR mergeado ([Estadísticas](#estadísticas)). |
| `make factory-doctor` | Comprueba el contrato del cliente y lista cada falla con su arreglo ([Comprobar el contrato](#comprobar-el-contrato)). |
| `make factory-init` | Crea los archivos del cliente que faltan, sin tocar los existentes ([Crear los archivos del cliente](#crear-los-archivos-del-cliente)). |

Para cambiar la factory en sí, los targets de calidad (`make check`, `make fmt`, `make test-integration`) están en el [`Makefile`](Makefile) de este directorio, y las convenciones, en [`AGENTS.md`](AGENTS.md).

## Cuando un Run frena

El mensaje dice la causa, el **Stage**, el **Attempt** y qué hacer, y queda también en `.factory/issue-<n>/driver.log`. Los casos más comunes:

- **Pregunta abierta** (`needs-info`): el **Implementer** dejó la pregunta en el issue o en el sub-issue. Contestala con un comentario ahí mismo, volvé a poner `ready-for-agent` y corré `make factory ISSUE=<n>` otra vez ([qué comentarios leen los agentes](#preguntas-y-respuestas)).
- **El contrato del cliente no se cumple**: `make factory-doctor`, arreglar, llevar el arreglo a la base y volver a correr.
- **Gate agotado u otra causa**: revisar el worktree y la auditoría en `.factory/issue-<n>/`, destrabar y volver a correr. Lo ya hecho no se repite.

La lista completa está en [Resume](#resume).

## Qué hay en este directorio

| Ruta | Qué es |
| --- | --- |
| [`cmd/`](cmd/) | Los programas: `factory` (el **Driver**), `doctor`, `dashboard` y `stats`. |
| [`driver/`](driver/) | El **Driver**: preflight, **Stages**, **Gate**, **Resume**, **Run Summary** y el schema de `tickets.json`. |
| [`roles/`](roles/) | Prompt, plantilla del **Brief** y schema del **Report** de cada **Role**: `implementer`, `reviewer` y `pr_writer`. Van embebidos en el binario. |
| [`claudecli/`](claudecli/), [`ghcli/`](ghcli/) | Los adapters del runtime `claude` y de GitHub (`gh`). |
| [`dashboard/`](dashboard/), [`stats/`](stats/) | El **Dashboard** y las estadísticas. |
| [`workspace/`](workspace/workspace.go) | El layout de `.factory/`, ramas y worktrees, compartido por el **Driver** y el **Dashboard**. |
| [`templates/`](templates/), [`scripts/`](scripts/) | Lo que copia `factory-init` y los scripts de `deploy` e `init`. |
| [`factory.mk`](factory.mk) | Los targets que el `Makefile` del cliente incluye. |
| [`docs/`](docs/) | Los ADRs y la [regla de `/to-tickets`](docs/to-tickets.md). |
| [`GLOSSARY.md`](GLOSSARY.md), [`AGENTS.md`](AGENTS.md), [`CODING_STANDARDS.md`](CODING_STANDARDS.md) | El vocabulario, las convenciones para cambiar la factory y su guía de estilo. |

---

# Referencia

El detalle de cada parte, en el orden en que la recorre un **Run**: cómo se instala y se configura, qué hace cada **Stage**, cómo se retoma y qué deja para auditar.

## Uso

Desde la raíz del repo:

```bash
make factory ISSUE=<n>
```

El target viene de [`factory.mk`](factory.mk), que el `Makefile` del cliente incluye (ver [Contrato del cliente](#contrato-del-cliente)). Compila y corre el **Driver** desde el código fuente sobre el issue `<n>`. Sin `ISSUE` (o con un valor que no es un número de issue) falla con un mensaje de uso. No forma parte de `make check`.

### Un Run no lanza otro

El **Driver** pone `FACTORY_RUN=<n>` en su entorno, así que la heredan todos los procesos que lanza: el **Gate**, los **Atomic Agents**, `git` y `gh`. Si al arrancar ya encuentra `FACTORY_RUN` con un valor, falla en el acto, antes de leer la config, tocar el repo o hablar con GitHub: dice que ya hay un **Driver** corriendo para el issue de la marca y que un **Run** no puede lanzar otro. Si la variable quedó en tu shell por error, borrala (`unset FACTORY_RUN`) y volvé a correr.

Además borra de su entorno las variables que le pasa make (`MAKEFLAGS`, `MFLAGS`, `MAKELEVEL`, `MAKEOVERRIDES` e `ISSUE`), para que un `make` dentro del **Gate** no herede el `ISSUE` del **Run**.

El exit code es 0 solo cuando el PR queda listo para review (o ya lo estaba). Si el **Run** frena, el mensaje dice la causa, el **Stage**, el **Attempt** y qué tenés que hacer.

### Log

Todo lo que el **Driver** informa sale por un único logger (`log/slog`, formato texto): cada línea lleva su hora (`time=`), su nivel (`level=INFO`, `WARN` o `ERROR`) y el mensaje en español. El log se ve en la terminal y además se agrega al final de `.factory/issue-<n>/driver.log`, un archivo por issue que acumula todos los arranques: ninguno borra lo que escribió otro, y el **Driver** no lo rota ni lo borra.

- Con nivel `INFO`: el preflight en verde, el PR listo, cada ticket que arranca en un **Run** con **Breakdown**, y el comienzo y el final de cada **Attempt**. Las dos líneas de un **Attempt** llevan su **Stage**, su **Role**, su ticket (el propio issue en un **Direct Run** y en los **Stages** de review y PR), su número y su **Resume**, y la del final suma su resultado (`outcome`) y, si falló, su causa (`cause`) y, si la causa es el **Gate**, `target=factory-gate`. Un **Attempt** cortado antes de tener resultado, por ejemplo porque se canceló el **Run**, termina con `outcome=error` y el error.
- Con nivel `INFO`, también el comienzo (`empieza el Gate`) y el final (`termina el Gate`) de cada **Gate** del ticket: el de cada **Attempt**, el que corre después del merge de un ticket y el final del PR. Llevan los mismos atributos que las líneas del **Attempt**: **Stage**, **Role**, ticket, número de **Attempt** y **Resume**. El **Gate** después del merge y el final no son de un **Attempt**, así que llevan `attempt=0`: el primero, `stage=integration`, `role=implementer` y el ticket mergeado; el final, `stage=pr`, `role=pr_writer` y el issue. La línea del final suma el resultado: `outcome=ok`, `outcome=failed` con `target=factory-gate` si quedó en rojo, o `outcome=error` y el error si no se pudo correr. Entre las dos líneas, el **Atomic Agent** ya devolvió su **Report** y lo que corre es el **Gate**. El preflight tiene sus propias líneas.
- Con nivel `WARN`: cada aviso que entra en el [**Run Summary**](#run-summary), el aviso de un **Run Summary** que no se pudo publicar, cada comentario de un autor sin permisos que [no entra en el **Brief**](#preguntas-y-respuestas) y cada aviso del contrato del cliente en el preflight.
- Con nivel `ERROR`: la causa por la que frena el **Run**, incluida una falla del preflight.

Los errores anteriores a conocer el issue (argumentos inválidos o el [guard de un **Run** dentro de otro](#un-run-no-lanza-otro)) van solo a la terminal, sin formato de log, y no crean ningún archivo.

El log nunca es un **Gate**: si `driver.log` no se puede abrir o escribir, el **Driver** avisa en la terminal, sigue solo con ella y el **Run** da el mismo resultado. El **Driver** nunca lee `driver.log` para decidir.

Mientras corre, el **Driver** además mantiene tomado `.factory/issue-<n>/driver.lock` con `flock`, desde que abre el log hasta que termina, con cualquier salida. El sistema operativo lo suelta si el proceso muere, aunque lo maten con `SIGKILL`. Así, quien mira `.factory/` distingue un **Run** vivo de uno interrumpido: si no puede tomar el bloqueo sin esperar, el **Driver** sigue corriendo; si puede, y el último arranque del log no tiene salida, el **Run** se interrumpió. El bloqueo solo informa, igual que el log: no impide lanzar otro **Driver** y el **Driver** nunca lo lee para decidir. Si no lo puede crear o tomar, por ejemplo porque otro **Driver** del mismo issue ya lo tiene, reintenta durante unos 100 ms y después avisa con nivel `WARN` y el **Run** da el mismo resultado. Un **Run** que arrancó con un **Driver** anterior a este bloqueo no lo tiene hasta su próximo **Resume**. El transcript de cada **Attempt** (`events.jsonl`) y los logs del **Gate** van aparte, en sus carpetas de [`.factory/`](#factory).

## Instalar y actualizar

La factory vive copiada en `factory/` de cada repo cliente. Desde el repo que tiene la versión que querés llevar, el mismo comando la instala en un cliente nuevo y la actualiza en uno que ya la tiene:

```bash
make -C factory deploy TO=<ruta absoluta del repo cliente>
```

`deploy` copia los archivos de la factory que git no ignora y reemplaza `factory/` del cliente entera: los archivos que la versión nueva ya no tiene desaparecen. No toca nada fuera de `factory/` ni crea los archivos del cliente (eso lo hace [`factory-init`](#crear-los-archivos-del-cliente)), y no commitea: el cambio queda sin commitear en el cliente, para revisarlo en un PR suyo. Al terminar dice qué versión instaló y, si actualizó, desde cuál.

La copia incluye los cambios sin commitear de la factory de origen, para que quien la cambia pueda probarla en un cliente antes de commitear. En ese caso la copia no corresponde a ningún commit aunque `VERSION` diga una versión, y `deploy` lo avisa al terminar. Para instalar una versión, `deploy` se corre desde un checkout limpio.

`TO` es la ruta absoluta de la raíz del repo cliente. Va absoluta porque `make -C` cambia de directorio antes de leerla, así que una ruta relativa no se resolvería contra el directorio desde el que se corrió `make`. Va la raíz porque `factory/` se instala al lado del `Makefile` del cliente, que la incluye como `factory/factory.mk`. `deploy` se niega con un mensaje y sin cambiar nada si:

- falta `TO`, no es un directorio o es una ruta relativa;
- `TO` no es un repo de git, o está dentro de uno pero no es su raíz;
- `TO` es el propio repo de origen, o un worktree suyo;
- `factory/` tiene cambios sin commitear en el cliente, incluidos archivos nuevos.

El cliente no edita `factory/`: sus ajustes van en sus propios archivos, así una actualización no pisa nada suyo. Si hace falta cambiar la factory, el cambio va al repo de origen y llega con el próximo `deploy`.

### Crear los archivos del cliente

Con la factory ya en `factory/`, desde la raíz del cliente:

```bash
make -f factory/factory.mk factory-init
```

Crea, a partir de [`templates/`](templates/), los archivos del [Contrato del cliente](#contrato-del-cliente) que todavía no existen, y nombra cada uno. Lo que el cliente tiene que completar lleva la marca `TODO(factory):`:

| Archivo del cliente | Template | Qué completa el cliente |
| --- | --- | --- |
| `Makefile` | [`templates/Makefile`](templates/Makefile) | Qué corre `factory-gate`. Hasta que lo completa, `make factory-gate` falla con la marca. |
| `factory.json` | [`templates/factory.json`](templates/factory.json) | El repo de GitHub (`github.repo`); el resto trae valores iniciales. |
| `AGENTS.md` | [`templates/AGENTS.md`](templates/AGENTS.md) | Qué es el proyecto, sus convenciones y sus comandos de calidad. Ya enlaza la regla de `/to-tickets`. |
| `CODING_STANDARDS.md` | [`templates/CODING_STANDARDS.md`](templates/CODING_STANDARDS.md) | La guía de estilo y cuándo preguntar. |
| `GLOSSARY.md` | [`templates/GLOSSARY.md`](templates/GLOSSARY.md) | Nada para empezar: un glosario sin términos es válido. |
| `CLAUDE.md` | [`templates/CLAUDE.md`](templates/CLAUDE.md) | Nada: importa `AGENTS.md`. |
| `.gitignore` | [`templates/gitignore`](templates/gitignore) | Nada: ignora `.factory/`. |
| `.github/ISSUE_TEMPLATE/factory.yml` | [`templates/issue-form.yml`](templates/issue-form.yml) | Nada. Es un formulario de issue de GitHub que arma un spec con la sección *Testing Decisions*; es una ayuda, porque el requisito es la sección en el issue y la comprueba el preflight. |

`factory-init` nunca modifica un archivo existente. Si a uno le falta una línea que la factory necesita, la muestra para que el cliente la pegue:

- en `Makefile`, `include factory/factory.mk`;
- en `.gitignore`, `.factory/`;
- en `AGENTS.md`, el enlace a la [regla de `/to-tickets`](docs/to-tickets.md) (`factory/docs/to-tickets.md`);
- en `CLAUDE.md`, `@AGENTS.md`.

No habla con GitHub ni commitea, así que correrlo dos veces da el mismo resultado: la segunda vez no crea nada y vuelve a mostrar las líneas que siguen faltando. La marca [`FACTORY_RUN`](#un-run-no-lanza-otro) no lo frena. No necesita Go, pero si falta lo avisa, porque `make factory` sí lo necesita. Una vez incluido `factory.mk` en el `Makefile`, también se corre como `make factory-init`.

### Comprobar el contrato

Con los archivos del cliente completos, desde su raíz:

```bash
make factory-doctor
```

Comprueba el [Contrato del cliente](#contrato-del-cliente), en el checkout y fuera de él, y lista todas las fallas juntas en la misma corrida, cada una con su arreglo. Sale con error si hay alguna y, si no, termina con `factory-doctor: OK`. Los avisos van al final y no lo hacen fallar. Comprueba:

- **Make:** que el `Makefile` incluya `factory/factory.mk` y defina `factory-gate`. Lo averigua leyendo la base de datos de make (`make -p -q`), sin correr `factory-gate` ni ninguna otra receta. Si todavía falta el `include`, se corre como `make -f factory/factory.mk factory-doctor`.
- **Archivos:** que `factory.json` sea válido, que existan los context pointers de `context_pointers`, que `AGENTS.md` enlace la regla de `/to-tickets` (`factory/docs/to-tickets.md`), que `CLAUDE.md` importe `AGENTS.md` (una línea `@AGENTS.md`), que git ignore `.factory/` y que no quede ningún `TODO(factory):` en los archivos del cliente: los que git no ignora, fuera de `factory/`. La marca citada como código, con un backtick justo antes, no cuenta, así la documentación del cliente puede nombrarla. Un archivo que no puede leer, por ejemplo por permisos, es una falla.
- **Git:** que existan el remoto `origin`, la rama base de `github.base_branch` en `origin` (mira `origin/<base>` tal como la conoce el checkout, sin `git fetch`) y una identidad (`user.name` y `user.email`).
- **GitHub:** que exista el `gh` de `github.executable`, que esté autenticado (`gh auth status`) y que el repo de `github.repo` tenga las etiquetas `ready-for-agent` y `needs-info`. Busca cada etiqueta por su nombre con la API GraphQL, así que la encuentra aunque el repo tenga más etiquetas de las que lista `gh label list`. No crea las que faltan: muestra el comando para crearlas (`gh label create <etiqueta> --repo <owner/name>`). Si `gh` falta o no está autenticado, no comprueba las etiquetas.
- **Runtime:** que cada runtime de `runtimes` tenga adapter en la factory (hoy solo `claude`), que exista su CLI y lo que pide su adapter. Un runtime sin adapter es una falla, con el arreglo «sacalo de runtimes en la config»; uno sin CLI no se chequea más allá. El de `claude` lee `claude plugin list --json` en la raíz del repo y exige el plugin `mattpocock-skills` instalado y activo en algún scope. Si está activo en una versión distinta de la que probó la factory (hoy la `1.3.1`), solo avisa. Si hay un `.mcp.json` en la raíz del repo, exige que sea un objeto JSON con un objeto `mcpServers`; si no hay, no avisa nada. El **Driver** no conoce esos formatos: el chequeo es del adapter.

Si `factory.json` es inválido, no comprueba los context pointers salvo `AGENTS.md`, la rama base, GitHub ni el runtime, porque salen de la config; los comprueba la próxima corrida. Los chequeos corren sobre cualquier directorio (`go run ./cmd/doctor -dir <checkout> -config <config>`), no solo sobre el checkout. Con GitHub solo lee: no escribe nada. La marca [`FACTORY_RUN`](#un-run-no-lanza-otro) no lo frena. Como corre desde el código fuente, necesita Go; si falta, lo dice.

`make factory` corre los mismos chequeos en su [preflight](#preflight), cada uno una vez, partidos en dos mitades: los del entorno (GitHub y el adapter y el CLI de cada runtime) al principio, antes de leer el issue, y los del directorio (make, archivos, git y lo que pide el adapter de cada runtime) sobre la base del **Run** y no sobre el checkout. `factory-doctor` sirve para corregir antes de commitear, y el preflight frena un **Run** cuyo entorno o cuya base no cumple el contrato.

### Versión

[`VERSION`](VERSION) tiene la versión de la factory, que empezó en `0.1.0`. Nada la sube sola: quien cambia la factory la sube a mano, editando el archivo en el mismo PR del cambio, así cada versión que llega a un cliente tiene su número. Un cliente sabe qué versión tiene leyendo su `factory/VERSION`.

## Contrato del cliente

Un cliente es el repo sobre el que corre el **Driver**: el que tiene los issues, la rama base y el **Gate**. El **Driver** da por hecho todo lo de esta lista y no lo configura. La regla del contrato ([ADR «Contrato del cliente»](docs/adr/0003-client-contract.md)) es que **todo requisito obligatorio tiene un chequeo y, si es un archivo del cliente, también un template**: [`factory-doctor`](#comprobar-el-contrato) lo comprueba en el checkout y el [preflight](#preflight), en la base del **Run**, así que un requisito que falta frena el **Run** antes de invocar un modelo.

Un cliente nuevo recorre estos pasos:

1. Desde el repo de origen, `make -C factory deploy TO=<ruta absoluta del cliente>` copia `factory/` (ver [Instalar y actualizar](#instalar-y-actualizar)).
2. En el cliente, `make -f factory/factory.mk factory-init` crea los archivos que faltan (ver [Crear los archivos del cliente](#crear-los-archivos-del-cliente)).
3. Completa cada `TODO(factory):` y pega las líneas que le indicó `factory-init`.
4. `make factory-doctor` lista todo lo que falta, con su arreglo, hasta terminar con `factory-doctor: OK` (ver [Comprobar el contrato](#comprobar-el-contrato)).
5. Con los archivos commiteados en la rama base, corre `make factory ISSUE=<n>`.

Para actualizar la factory, repite los pasos 1 y 4. Un test de la factory ([`contract_test.go`](contract_test.go)) hace este recorrido en un repo vacío, con `gh` y `claude` falsos, y comprueba que `factory-doctor` nombra cada requisito de esta lista cuando falta.

**En el repo**

- **Un `Makefile` en la raíz que incluye [`factory.mk`](factory.mk)** con una línea, sin copiar recetas:

  ```make
  include factory/factory.mk
  ```

  `factory.mk` trae `make factory`, que recibe el issue en `ISSUE` y corre el **Driver** con `-issue`, `-repo` (la raíz del repo cliente) y `-config` (`factory.json` de la raíz). Sin `ISSUE`, o con un valor que no es un número de issue, falla con el mensaje de uso sin lanzar el **Driver**. Incluido al principio del `Makefile`, no cambia su target por defecto, y sus recetas corren con `/bin/sh`, no con el `SHELL` del cliente. Como el **Driver** corre desde el código fuente (`go run ./cmd/factory`), hace falta en la máquina el toolchain de Go que pide `go.mod`, aunque el cliente use otro lenguaje; si falta, `make factory` lo dice.
- **Un target `factory-gate`** en ese `Makefile`: es el **Gate** del ticket, y el cliente decide qué corre adentro, por ejemplo `factory-gate: check test-integration`. El **Driver** corre `make factory-gate` en cada worktree (después de cada **Attempt** del **Implementer**, después del merge de un ticket de un **Breakdown** y como **Gate** final del PR) y solo mira el exit code: un `factory-gate` que da verde sin verificar nada deja pasar cualquier cambio. `factory-doctor` comprueba que el `Makefile` incluya `factory.mk` y defina `factory-gate`, sin correrlo; el preflight lo corre sobre la base, así que tiene que existir y estar en verde ahí. El **Run Summary** y el PR nombran `factory-gate`; el target interno que falló se ve en su log.
- **La config del Driver**, versionada en el repo (por convención, `factory.json` en la raíz del repo cliente: es el valor por defecto de `-config`). Parte del template [`templates/factory.json`](templates/factory.json), que crea `factory-init`; los campos están en [Config](#config). `factory-doctor` y el preflight comprueban que sea válida.
- **Los context pointers de `context_pointers`** (por defecto `AGENTS.md`, `CODING_STANDARDS.md` y `GLOSSARY.md`), como rutas relativas a la raíz. Cada **Brief** los nombra en ese orden, con `AGENTS.md` siempre primero. Los **Roles** leen ahí las convenciones y los comandos de calidad del proyecto, y el **Implementer** decide con los estándares que apuntan lo que el spec no fija. [`factory-doctor`](#comprobar-el-contrato) comprueba que existan en el checkout y el [preflight](#preflight), en la base del **Run**.
- **`CLAUDE.md` que importa `AGENTS.md`**, con una línea `@AGENTS.md`: así el runtime `claude` carga `AGENTS.md` en cada **Atomic Agent**.
- **`.factory/` ignorada por git.** Ahí van los worktrees del **Run**, el **Breakdown** local y la auditoría de cada **Attempt**; sin ignorarla, quedan como cambios sin versionar del checkout.
- **Ningún `TODO(factory):` pendiente** en los archivos del cliente fuera de `factory/`: es la marca de lo que un template deja por completar. Citada como código (`` `TODO(factory):` ``), por ejemplo en una guía del cliente, no está pendiente.
- **Opcional, para el runtime `claude`: un `.mcp.json` en la raíz** con los servidores MCP de los **Atomic Agents**, en el formato de `claude` (un objeto con un objeto `mcpServers`). Es la única forma de darles MCP: los **Atomic Agents** corren [aislados de la configuración personal](#claude), así que sin este archivo corren sin ningún servidor MCP. Cada servidor suma contexto, y tokens, a cada invocación de cada **Role** y de cada subagente: declará solo los que necesitan. No lleva template. Si existe, [`factory-doctor`](#comprobar-el-contrato) y el [preflight](#preflight) comprueban que `claude` lo pueda leer ([ADR «Los Atomic Agents corren aislados de la configuración personal»](docs/adr/0006-isolated-atomic-agents.md)).

**En GitHub**

- **La rama base de `github.base_branch`** (por defecto `main`) en `origin`. El **Driver** crea la rama del **Run** desde `origin/<base>`, calcula el punto fijo del review contra `origin/<base>` y abre el PR contra `<base>`. El remoto se llama `origin`, y eso no se configura. `factory-doctor` comprueba que existan `origin` y `origin/<base>`.
- **Las etiquetas `ready-for-agent` y `needs-info`.** El preflight exige `ready-for-agent` en el issue; un ticket solo entra en la frontera con ella. El **Driver** la cambia por `needs-info` cuando un **Implementer** devuelve `open_question`. [`factory-doctor`](#comprobar-el-contrato) comprueba que existan las dos.
- **Una sección *Testing Decisions* en el issue**: un encabezado de markdown con ese texto, de cualquier nivel. El preflight rechaza el issue sin ella.

**Si usa Breakdown**

- **La regla de `/to-tickets`.** El skill `/to-tickets` publica los tickets por su cuenta; con la factory no tiene que publicar nada, sino escribir el **Breakdown** en `.factory/issue-<n>/tickets.json` según [`driver/tickets.schema.json`](driver/tickets.schema.json) (ver [Breakdown](#breakdown)). La regla está en [`docs/to-tickets.md`](docs/to-tickets.md) y el `AGENTS.md` del cliente la enlaza (`factory/docs/to-tickets.md`), sin copiarla: es lo que lee quien corre `/to-tickets`, y así la regla se actualiza con la factory. `factory-doctor` y el preflight exigen el enlace aunque el cliente todavía no use **Breakdown**, porque cualquier issue puede pedirlo.

**En la máquina de quien corre el Run**

- **`gh` autenticado** contra el repo de `github.repo`. `factory-doctor` y el preflight corren `gh auth status`.
- **El CLI de cada runtime** de `runtimes` (hoy `claude`), en el ejecutable que declara la config, y un adapter de la factory para cada uno. `factory-doctor` y el preflight comprueban las dos cosas.
- **El plugin `mattpocock-skills`** en ese runtime. Los prompts de los **Roles** invocan sus skills por nombre: `mattpocock-skills:tdd` (**Implementer**), `mattpocock-skills:code-review` (**Reviewer**) y `mattpocock-skills:pr` (**PR Writer**). La factory se probó con la versión `1.3.1`. [`factory-doctor`](#comprobar-el-contrato) y el [preflight](#preflight) comprueban que esté activo; con otra versión solo avisan. Se sigue instalando en el `claude` de quien corre el **Run**, aunque los **Atomic Agents** no cargan sus plugins: el adapter les pasa solo este, desde donde está instalado (ver [`claude`](#claude)).
- **Una identidad de git** (`user.name` y `user.email`) en el checkout: los commits del **Run** salen con ella. `factory-doctor` y el preflight comprueban que exista.

**Sugerencias, sin chequeo**

No son parte del contrato: el **Driver** termina con el PR listo para review, antes del merge, así que no las necesita. Cada cliente las decide en los ajustes de su repo en GitHub.

- **Estrategia de merge:** solo squash, con el título y el cuerpo del PR como mensaje. El título del PR sale en Conventional Commits; los commits intermedios del **Run** (`Refs #<ticket>`) no.
- **Borrar la rama al mergear,** para que no queden colgadas la rama del **Run** ni las de sus tickets.

## Config

La config del **Driver** es del repo cliente: va versionada en `factory.json`, en su raíz. `make factory` se la pasa con `-config`, y sin ese flag el **Driver** busca `factory.json` en el directorio en el que corre. El **Driver** la carga y valida al arrancar, y una config inválida frena el **Run** con un mensaje que nombra el campo.

La factory trae el template [`templates/factory.json`](templates/factory.json) como punto de partida para un cliente nuevo: `factory-init` lo copia y el cliente completa `github.repo`. Los tests de la factory validan el template completado y nunca leen la config de un cliente.

| Campo | Qué declara |
| --- | --- |
| `github.executable`, `github.repo` | El ejecutable de `gh` y el repo (`owner/name`) del adapter real de GitHub. |
| `github.base_branch` | La rama base del **Run** en `origin`: de ahí sale la rama del **Run**, contra ella se calcula el punto fijo del review y se abre el PR. Si falta, es `main`. |
| `context_pointers` | Las rutas, relativas a la raíz del repo, que nombra cada **Brief** en este orden, para los tres **Roles**. Tiene que empezar con `AGENTS.md`. Si falta, son `AGENTS.md`, `CODING_STANDARDS.md` y `GLOSSARY.md`. |
| `runtimes.<runtime>.executable` | El ejecutable de cada runtime. Una ruta sin `/` se busca en el `PATH`. Los tests apuntan acá a un `claude` falso. |
| `roles.<role>.<runtime>` | `model`, `effort` y `timeout` (duración de Go, como `45m`) de cada **Role** (`implementer`, `reviewer`, `pr_writer`) en cada runtime declarado. |
| `concurrency.implementers` | Cuántos tickets de un **Breakdown** corren a la vez, contando las correcciones de su integración. Al menos 1; si falta, son 3. La integración tiene un solo carril. |
| `review.single_agent_max_lines` | Hasta cuántas líneas cambiadas desde el punto fijo (agregadas más borradas de `git diff --numstat`; un archivo binario no suma) revisa el **Reviewer** solo, sin subagentes, en modo `un agente`. Por encima, revisa en modo `dos ejes`. El límite es inclusivo. Si falta, son 400; `0` es siempre `dos ejes`. No puede ser negativo. Ver [Stage de review](#stage-de-review). |
| `attempts.<stage>` | **Attempts** de cada **Stage** (`implementation`, `integration`, `review`, `pr`). Si falta, son 2. Al menos 1. Los de `integration` son los del **Implementer** de un ticket para resolver los conflictos del merge de la rama del **Run** o dejar su **Gate** en verde después del merge. |
| `gate.failure_log_lines` | Cuántas líneas del final del log de `make factory-gate` en rojo viajan en la falla. |

Lo que corre el **Gate** no está en la config: es el target `factory-gate` del `Makefile` del cliente. Una config que todavía tiene `gate.targets` frena con un mensaje que muestra la regla de `factory-gate` que reemplaza a esa lista (por ejemplo, `factory-gate: check test-integration`); se la agrega al `Makefile` y se borra `gate.targets` de la config.

## `FACTORY_RUNTIME`

Elige el runtime de los **Atomic Agents**. Hoy el único válido es `claude`, que también es el valor por defecto: cualquier otro valor frena el preflight. El preflight comprueba que el ejecutable que la config declara para ese runtime exista.

### `claude`

Cada **Attempt** es una invocación headless de `claude -p` (adapter [`claudecli`](claudecli)) en el worktree del **Run**, o en el del ticket para la implementación y la integración de un ticket de un **Run** con **Breakdown**:

- El **Brief** entero, con el prompt del **Role**, va por la entrada estándar.
- El modelo y el effort del **Role** salen de la config (`--model`, `--effort`), y el schema del **Report** va en `--json-schema`.
- Cada **Atomic Agent** corre aislado de la configuración personal de quien lanza el **Driver** ([ADR 0006](docs/adr/0006-isolated-atomic-agents.md)), con estos flags:
  - `--strict-mcp-config`: sin los servidores MCP del usuario ni los de claude.ai. Solo los del [`.mcp.json` del cliente](#contrato-del-cliente), si existe en la raíz del worktree, que van en `--mcp-config <ruta absoluta>`.
  - `--setting-sources project`: solo los settings del proyecto, sin los plugins, los hooks ni el `CLAUDE.md` de usuario, ni `.claude/settings.local.json`. El `CLAUDE.md` del repo sí carga.
  - `--plugin-dir <installPath>` del plugin `mattpocock-skills`, para que los **Roles** invoquen sus skills por nombre. El adapter lo lee de `claude plugin list --json` en el worktree antes de cada invocación: la entrada activa, la de la versión `1.3.1` si hay más de una activa y si no la primera. Sin ninguna activa, no lanza `claude` y el **Driver** frena sin más **Attempts**.

  No usa `--bare`, que no lee el login de claude.ai, ni `--disable-slash-commands`, que apaga los skills de los **Roles**.
- La salida es un evento JSON por línea (`--output-format stream-json --verbose`): mensajes, tool calls y sus resultados. Cada línea va al [transcript del **Attempt**](#seguir-un-attempt-en-vivo) a medida que llega. El evento `"type": "result"` trae el **Report**, los tokens y el error; no siempre es la última línea (después pueden llegar eventos `system`) y, si llega más de uno, vale el último. El **Report** es el último `structured_output` que haya llegado, aunque esté en un evento `result` anterior: cuando un subagente en segundo plano termina después del **Report**, claude le da al **Role** otro turno, que puede cerrar con un `result` en prosa. Si ningún evento `result` trae `structured_output`, el **Report** es el `result` del último; el **Driver** lo valida contra el schema por su cuenta.
- Los tokens salen de `modelUsage` del último evento `result`, que trae lo que consumió toda la invocación, por modelo y con los subagentes incluidos. Cada tipo de entrada se suma por separado sobre todos los modelos: los nuevos de `inputTokens`, la escritura de cache de `cacheCreationInputTokens` y la lectura de cache de `cacheReadInputTokens`; los de salida suman `outputTokens`. Los eventos `result` anteriores no se suman: el último ya trae el acumulado. Si `modelUsage` falta o está vacío, salen de `usage`, que no incluye a los subagentes, con la misma regla (`input_tokens`, `cache_creation_input_tokens` y `cache_read_input_tokens`), y si tampoco hay `usage` quedan en `null`. El total se anota bajo el modelo configurado del **Role**, aunque un subagente haya usado otro modelo. Antes los tokens salían siempre de `usage`, así que las cifras de **Runs** anteriores cuentan de menos los **Attempts** con subagentes y no son comparables con las nuevas.
- Un exit code distinto de cero, una salida sin evento `result` o un evento `result` con `is_error` son una [falla `runtime`](#falla-runtime), distinta de un **Report** fuera de schema. El adapter lee la salida aunque el exit code sea distinto de cero y decide si reintentar:

  | Salida de `claude` | Qué hace el **Driver** |
  | --- | --- |
  | Sin un evento `result` legible (incluido un `claude` que no llega a arrancar, un error del adapter antes de lanzarlo o una salida que no es JSON) | Frena sin más **Attempts**, con el stderr de `claude`. |
  | Evento `result` con error y `api_error_status` 4xx distinto de 408 y 429 (por ejemplo, un modelo que no existe) | Frena sin más **Attempts**, con el `result` del evento. |
  | Cualquier otro error con evento `result`: 408, 429, 5xx o sin `api_error_status` | Reintenta mientras queden **Attempts**. |

  Si el evento `result` con error trae `modelUsage` o `usage`, sus tokens cuentan igual, con la misma regla; sin evento `result` quedan en `null`.
- El timeout del **Role** lo aplica el **Driver** con el contexto de la invocación: cuando ese contexto termina (por timeout o porque el **Driver** se interrumpe), el adapter corta `claude` y todo lo que lanzó. `claude` corre en su propio grupo de procesos, pero lanza cada comando de su herramienta Bash en otro grupo, así que cortar solo su grupo dejaría vivos el shell, `make` o los tests. Por eso el corte va en dos pasos:
  1. Le manda SIGTERM al grupo de `claude`, que así termina sus propios comandos, y le da hasta 5 segundos para salir.
  2. Cuando `claude` sale, o al vencer ese plazo, manda SIGKILL a su grupo y a cada descendiente que vio mientras `claude` vivía (los busca con `ps`, en macOS y en Linux), estén en el grupo que estén, junto con los descendientes de esos.

  Después espera a que no quede vivo ninguno de esos procesos, pero como mucho 5 segundos más: si alguno sigue vivo al vencer ese plazo, la invocación vuelve igual y no avisa. Así vuelve en unos segundos aunque `claude` ignore la señal. Hay casos que el corte no alcanza, y tampoco los avisa:
  - Un proceso que se desligó a propósito del árbol de `claude` antes del corte.
  - Si `ps` falla, el adapter no ve los descendientes y solo corta el grupo de `claude`.
  - Si `claude` sale por su cuenta justo cuando termina el contexto, el adapter ya no puede buscar sus descendientes y solo corta su grupo.

  Un **Attempt** cortado es un corte aunque `claude` salga con código 0 o alcance a emitir un evento `result`: el error envuelve el del contexto, y el timeout cuenta como **Attempt** fallido con causa `timeout`, no `runtime`.
- Permisos, como defensa extra (el control es el **Gate** de efectos laterales): nadie pregunta (`--permission-prompts none`); todos los **Roles** pueden usar skills, subagentes, `make` y `git status`, `diff`, `log`, `show` y `merge-base`, y tienen prohibidos commit, checkout, switch, reset, stash, merge, rebase, push y `gh`. Ningún **Role** puede usar `ScheduleWakeup`: una invocación es de una sola pasada, y un despertar le da otro turno después del **Report**. El **Implementer** además edita archivos (`acceptEdits`). El **Reviewer** y el **PR Writer** no editan (`dontAsk`, sin `Edit` ni `Write`).
- La sesión no se guarda (`--no-session-persistence`): el registro de lo que hizo el **Atomic Agent** es el transcript del **Attempt**.

### Seguir un Attempt en vivo

Cada **Attempt** escribe sus eventos (mensajes, tool calls y sus resultados) en `events.jsonl`, en su carpeta de [`.factory/`](#factory), a medida que ocurren. El **Driver** le pasa el destino al runtime: solo él conoce las carpetas de `.factory/`. Para seguir el **Attempt** que corre:

```sh
tail -f .factory/issue-<n>/attempts/resume-<r>/<attempt>/events.jsonl | jq .
```

Lo escrito queda en el archivo aunque el **Attempt** falle, se corte por timeout o termine sin evento `result`, así que sirve también para auditarlo después. Si el transcript no se puede crear o escribir, el **Driver** avisa en el **Run Summary** y el **Attempt** da el mismo resultado: el transcript nunca es un **Gate**. Solo el runtime `claude` escribe eventos.

El aviso de un transcript que falla va al **Run Summary** y al [log](#log), una vez por **Attempt** y al terminar ese **Attempt**; no hay aviso en vivo. Quien sigue un **Attempt** en vivo nota la falla porque `events.jsonl` deja de crecer, o no existe; desde la primera escritura que falla, el **Driver** descarta el resto de los eventos de ese **Attempt**.

## Preflight

Falla cerrado: no crea ramas ni publica nada en GitHub. Antes de leer el issue, carga la config, y frena si es inválida; comprueba que `FACTORY_RUNTIME` sea un runtime de `runtimes` y corre, una sola vez, la mitad del entorno del [Contrato del cliente](#contrato-del-cliente): que `gh` exista y esté autenticado, que el repo tenga las etiquetas `ready-for-agent` y `needs-info`, y que cada runtime de `runtimes` tenga adapter y CLI. Si algo de eso falla, frena con todas las fallas juntas, cada una con su arreglo, bajo «el entorno no cumple el contrato del cliente», el mismo formato y los mismos mensajes de `factory-doctor`. Así, un `gh` sin autenticar sale como «`gh` no está autenticado: …» con el arreglo «corré `gh auth login`», y un CLI que falta, como «el runtime `<x>` no está disponible: no se encuentra su CLI …».

Después rechaza el issue si:

- no tiene la etiqueta `ready-for-agent`;
- tiene algún bloqueante (`blockedBy`, una dependencia nativa de GitHub) que no está cerrado, sea de este repo o de cualquier otro. El motivo del cierre no importa: uno cerrado como *not planned* deja de bloquear, la misma regla de los tickets de un **Breakdown**. El estado de cada bloqueante viene con su repo, así que uno de otro repo nunca se confunde con el issue de este repo que tiene su mismo número. El mensaje lista todos los bloqueantes abiertos, como `#n` los de este repo y como `owner/repo#n` los de otro, por ejemplo «el issue #174 está bloqueado por #173 (abierto), acme/api#12 (abierto)», y frena igual en un **Resume**. No hay flag para saltearlo: cerrá los bloqueantes o sacá la dependencia en GitHub y volvé a correr. Si no se puede leer `blockedBy`, frena con el error de lectura del issue;
- su cuerpo no tiene un encabezado *Testing Decisions*;
- su **Breakdown** local (`.factory/issue-<n>/tickets.json`) es inválido: no cumple el schema, repite un `id`, un `blocked_by` apunta a un `id` que no existe o los `blocked_by` forman un ciclo (ver [Breakdown](#breakdown));
- tiene sub-issues sin el marcador del **Driver** y su **Breakdown** todavía no está publicado: hay que sacarlos del issue;
- no se pueden leer sus sub-issues o el comentario que marca el **Breakdown** como publicado;
- su cuerpo, o el de un ticket todavía abierto de su **Breakdown** (de `tickets.json` sin publicar o un sub-issue publicado), nombra una ruta absoluta que existe en el disco y está afuera del checkout: los **Atomic Agents** solo leen el repo y la rama del **Run**. Cuenta en prosa, entre backticks o en un bloque de código, también si empieza con `~/` o va después de `=` o `:`. El mensaje lista cada ruta con el issue o ticket que la nombra. Pasan una ruta relativa al repo, una absoluta dentro del checkout, una que no existe, un link a GitHub y cualquier ruta bajo `/tmp`, `/private/tmp`, `/dev` o `/usr`;
- la base no cumple la mitad del directorio del [Contrato del cliente](#contrato-del-cliente);
- el **Gate** del ticket da rojo sobre la base.

La base es la rama del **Run** (`origin/factory/issue-<n>`) si ya existe en el remoto, como en un **Resume**, o `origin/<base>` (la rama de `github.base_branch`) si no. El preflight la saca en un worktree desprendido bajo `.factory/issue-<n>/worktrees/preflight`, que el **Driver** borra al terminar, y ahí corre dos comprobaciones en orden:

1. **El contrato.** La mitad del directorio de los chequeos de [`factory-doctor`](#comprobar-el-contrato) (make, archivos, git y lo que pide el adapter de cada runtime cuyo CLI encontró la mitad del entorno), con el mismo código y sin una segunda lista, pero sobre los archivos de la base, que es lo que leen los **Atomic Agents**, y no sobre el checkout. La config se sigue leyendo del checkout (`-config`). Un requisito que está en el checkout pero no en la base, por ejemplo un archivo sin commitear o sin pushear, frena el **Run**. Si falta alguno, el preflight frena antes de correr el **Gate**, sin invocar al runtime, crear ramas ni publicar nada en GitHub, y el mensaje lista todas las fallas con su arreglo, en la terminal y en `driver.log`. Los avisos, como una versión del plugin distinta de la que probó la factory, salen en el log con nivel `WARN` y no frenan el **Run**.
2. **El Gate.** El log de `make factory-gate` queda en `.factory/issue-<n>/preflight/<k>/factory-gate.log`.

Un **Run** abierto antes de que el preflight comprobara el contrato puede tener una rama sin los archivos que pide: el **Resume** frena hasta que se lleve la rama base a la rama del **Run**.

## Stage de implementación de un Direct Run

Después del preflight, el **Driver**:

1. Crea o actualiza el **Run Summary** en el issue.
2. Crea la rama `factory/issue-<n>` desde la base del preflight y su worktree en `.factory/issue-<n>/worktrees/run`.
3. Arma el **Brief** del **Implementer** con su prompt, plantilla y schema de [`roles/implementer/`](roles/implementer) (embebidos en el binario) y lo invoca por el runtime.
4. Valida el **Report** contra el schema por su cuenta. Si es `done`, corre el **Gate** del ticket en el worktree.
5. Con el **Gate** verde, commitea todo el worktree con `Refs #<n>`, el trailer `Factory-Run: <n>` y un `Behavior-Change:` por cada **Behavior Change** (un `done` sin diff queda como commit vacío), pushea la rama y abre el PR en draft con `Closes #<n>`.

Un **Report** fuera de schema, una falla del runtime, un `status` distinto de `done` o un **Gate** en rojo frenan el **Run** sin commitear.

### Falla `runtime`

Un runtime que termina sin devolver el **Report**, sin que haya vencido el timeout del **Role** ni se haya cancelado el **Run**, es un **Attempt** fallido con causa `runtime`, distinta de `schema`, que queda solo para un **Report** que no cumple el schema de su **Role**. Quien decide si reintentar es el adapter del runtime, no el **Driver**:

- Si otro **Attempt** puede devolver el **Report** (un corte transitorio de la API, por ejemplo), el **Driver** reintenta sin espera mientras le queden **Attempts** al **Stage**. Si se agotan, el **Run** sale con causa `runtime`.
- Si no, porque todos los **Attempts** repetirían la falla (un error de la config o del adapter), el **Run** frena en ese **Attempt**, sin gastar los que quedan, con causa `runtime` y un mensaje que lleva el error del runtime, apunta a la config del **Driver** y al adapter, y dice cómo retomar. En un **Run** con **Breakdown** es un freno de un ticket como cualquier otro.

Los tokens que el runtime informe junto con el error cuentan en el **Run Summary**.

Los commits salen con la identidad de git del checkout (`user.name` y `user.email`).

## Breakdown

Un **Breakdown** arranca local: `/to-tickets <n>` no publica nada, sino que escribe el **Breakdown** aprobado en `.factory/issue-<n>/tickets.json`. El **Driver** lo lee de `.factory/` del checkout desde el que corre `make factory`, así que `/to-tickets` tiene que correr en ese mismo checkout: un `tickets.json` escrito en otro worktree no existe para el **Driver**, que correría el issue como **Direct Run**.

El archivo cumple [`driver/tickets.schema.json`](driver/tickets.schema.json), que va embebido en el binario: un objeto con `tickets`, una lista no vacía de tickets, cada uno con exactamente estos campos:

| Campo | Qué es |
| --- | --- |
| `id` | Identificador local del ticket: empieza con una letra o un dígito y sigue con letras, dígitos, `.`, `_` o `-`. |
| `title` | El título del sub-issue (no vacío). |
| `body` | El cuerpo del sub-issue (no vacío). |
| `blocked_by` | Los `id` de los tickets que lo bloquean (puede estar vacía). |

```json
{
  "tickets": [
    {"id": "core", "title": "…", "body": "…", "blocked_by": []},
    {"id": "docs", "title": "…", "body": "…", "blocked_by": ["core"]}
  ]
}
```

El preflight valida el archivo contra el schema y, además, lo que el schema no puede: que los `id` sean únicos, que cada `blocked_by` nombre un ticket del archivo y que las dependencias no tengan ciclos (el mensaje muestra el ciclo, como `"a" → "b" → "a"`). Un `tickets.json` inválido frena el preflight con la ruta del archivo y la causa, aunque el **Breakdown** ya esté publicado.

## Stage de publicación

Es el primer **Stage** de un **Run** con **Breakdown**, sin **Attempts**. Mientras el issue no tenga el comentario con el marcador `<!-- factory:breakdown-published -->`, el **Driver**:

1. Crea, en el orden del archivo, cada ticket de `tickets.json` que todavía no tiene su sub-issue, con `ready-for-agent` y el marcador `<!-- factory:ticket <n>/<id> -->` al final del cuerpo. El marcador es lo que lo identifica: un ticket que ya tiene un sub-issue con su marcador no se vuelve a crear.
2. Marca cada `blocked_by` como dependencia nativa de GitHub (el sub-issue queda bloqueado por el de su bloqueante), salvo las que ya existen.
3. Deja en el issue el comentario con el marcador, que lista los sub-issues publicados.

Por eso la publicación es idempotente: si se corta a mitad de camino, el **Resume** la completa sin duplicar sub-issues ni dependencias. Para completarla hace falta el **Breakdown** local. Si falta y ya hay sub-issues publicados sin el comentario de publicación, el **Stage** frena y pide restaurar `tickets.json` (o volver a correr `/to-tickets <n>` con los mismos `id`). Si la publicación se cortó antes de crear el primer sub-issue y falta `tickets.json`, no queda rastro del **Breakdown**: el **Driver** corre el issue como **Direct Run**.

Con el comentario publicado, manda GitHub: el **Driver** no vuelve a crear tickets ni a marcar bloqueos, haga lo que se haga en GitHub o en `.factory/`. Un sub-issue editado queda como está, uno borrado no se vuelve a crear, una dependencia sacada no se vuelve a agregar, `tickets.json` cambiado (si sigue siendo válido) o borrado no cambia nada (uno inválido frena el preflight, ver [Breakdown](#breakdown)), y un sub-issue sin el marcador (porque se lo sacaron, o porque se sumó a mano) es un ticket más del **Run**.

## Frontera

Después de publicar, el **Driver** lee los tickets de GitHub: los sub-issues del issue, con sus etiquetas, su estado y sus `blockedBy`. Un ticket está hecho cuando la rama del **Run** en el remoto tiene su commit `Refs #<t>` con `Factory-Run: <n>`; un commit `Refs #<t>` de otro **Run** no cuenta.

Un ticket entra en la frontera cuando no está hecho, tiene `ready-for-agent` y está desbloqueado: cada issue de su `blockedBy` está hecho o cerrado en GitHub, sea un ticket del **Run** o un issue de afuera. De la frontera corre primero el que aparece antes en la lista de sub-issues del issue en GitHub: el orden de publicación, salvo que se reordenen.

Cuando ningún ticket puede correr y quedan tickets sin hacer, el **Run** frena sin review, con el PR en draft si ya existe (se abre con el primer ticket integrado), y el mensaje dice por qué espera cada uno: `needs-info`, sin `ready-for-agent` o bloqueado por qué issues. Con algún ticket en `needs-info`, la causa de la salida es `open_question`.

## Concurrencia

Corren hasta `concurrency.implementers` tickets a la vez (3 si la config no lo dice), cada uno en su rama local `factory/ticket-<t>` y su worktree `.factory/issue-<n>/worktrees/ticket-<t>`, creados desde la punta de la rama del **Run**. El **Implementer** de un ticket recibe el sub-issue como ticket y el issue como padre, con los **Attempts** de `attempts.implementation` y el **Gate** del ticket, igual que en un **Direct Run**.

La integración tiene un solo carril: los tickets se integran de a uno, en el orden en que terminan. Un ticket ocupa su lugar hasta que se integra, así que los **Attempts** del **Implementer** en su integración cuentan dentro de `concurrency.implementers`: nunca hay más **Implementers** en vuelo que ese límite.

Si un ticket devuelve `open_question`, el **Driver** comenta las preguntas en su sub-issue, le cambia `ready-for-agent` por `needs-info`, lo registra en el **Run Summary** y lo saltea junto con los que dependen de él; el resto sigue. Cualquier otro freno de un ticket (`blocked`, una falla `runtime` que frena sin reintentar, o **Attempts** agotados por `gate`, `conflict`, `schema`, `runtime`, timeout o efecto lateral) frena el **Run**: no arranca ningún ticket más, los que están corriendo terminan sus **Attempts** y se integran si quedan hechos, y el **Run** sale con todos los errores, el primero como causa. El worktree del ticket que frenó queda para auditar.

## Stage de integración

Con el ticket hecho y su **Gate** en verde, el **Driver**:

1. Commitea el worktree del ticket con `Refs #<t>`, `Factory-Run: <n>` y un `Behavior-Change:` por cada **Behavior Change**.
2. Mergea la punta de la rama del **Run** en la rama del ticket (`--no-ff`), salvo que la rama del ticket ya la tenga.
3. Si el merge no tiene conflictos, lo commitea (`Refs #<t>`, `Factory-Run: <n>`) y corre el **Gate** del ticket. En rojo, invoca al **Implementer** con la falla `gate`: `make factory-gate`, las últimas líneas del log, los SHAs de los dos lados y el **Report** de la implementación.
4. Si el merge tiene conflictos, lo deja a medias en el worktree e invoca al **Implementer** con la falla `conflict`: los archivos en conflicto, los SHAs de los dos lados y el **Report** de la implementación. El **Implementer** resuelve cada archivo y lo marca con `git add`, sin commitear. Un **Attempt** falla por `conflict` si queda una ruta sin resolver o un archivo con marcadores de conflicto, y por `side_effect` si aborta el merge; el siguiente **Attempt** arranca del merge recreado, con sus conflictos. Resuelto el merge, el **Driver** lo commitea con el resumen y los **Behavior Changes** del **Implementer** y corre el **Gate**.
5. Si el **Implementer** cambió algo más para dejar el **Gate** en verde, lo commitea aparte con `Refs #<t>` y `Factory-Run: <n>`.
6. Comprueba que la rama del ticket avanza por fast-forward desde la punta de la rama del **Run** y la pushea como la rama del **Run**, sin `--force`: el remoto solo la acepta como fast-forward.
7. Borra el worktree y la rama local del ticket, abre el PR en draft si todavía no existe (después del primer ticket integrado) y regenera su cuerpo.

Las correcciones de la integración tienen sus propios **Attempts** (`attempts.integration`). Si se agotan, el **Run** frena como con cualquier **Stage** agotado. Si el **Implementer** devuelve `open_question` en la integración, el ticket se saltea igual que en la implementación.

Con todos los tickets hechos, el **Run** sigue con el [Stage de review](#stage-de-review) y el [Stage de PR](#stage-de-pr) sobre la rama del **Run**, como un **Direct Run**: el commit del review lleva `Refs #<n>`, y en las correcciones el ticket del **Implementer** es el issue.

## Cuerpo del PR de un Run con Breakdown

Hasta que lo escribe el **PR Writer**, el **Driver** mantiene el cuerpo del PR en draft y lo regenera después de cada ticket integrado o salteado:

- una línea `Closes #<t>` por cada ticket hecho, y `Closes #<n>` solo cuando están hechos todos;
- una sección «Preguntas abiertas» que lista cada ticket en `needs-info` sin hacer (`- #<t>`): la pregunta está en el sub-issue, que GitHub enlaza.

En el **Stage** de PR, el cuerpo final es el Summary, la Evidence y el Merge Danger del **PR Writer**, con el resultado del **Gate** final en la Evidence y una línea `Closes` por cada ticket y otra para el issue (ver [Stage de PR](#stage-de-pr)).

## Stage de review

Después de la implementación, con el PR en draft, el **Driver**:

1. Hace `git fetch` y calcula el punto fijo: el merge-base de la rama del **Run** con `origin/<base>`, la rama de `github.base_branch`.
2. Cuenta las líneas cambiadas desde el punto fijo hasta `HEAD` con `git diff --numstat` (agregadas más borradas; un archivo binario no suma) y elige el modo del review. Hasta `review.single_agent_max_lines` líneas, inclusive, es `un agente`: el **Reviewer** revisa sin subagentes, en dos pasadas en su propio contexto, primero Standards y después Spec. Por encima, o con `0`, es `dos ejes`: el **Reviewer** solo orquesta y lanza un subagente por eje, que leen los estándares y el código; el del eje Spec recorre una por una las Implementation Decisions. El **Brief** trae el modo, las líneas y los archivos del diff en la sección «Modo de review», así que nadie corre `git diff` entero solo para ver que no está vacío. El modo se recalcula cada vez que el **Driver** invoca al **Reviewer**, también en un **Resume**.
3. Invoca al **Reviewer** ([`roles/reviewer/`](roles/reviewer)) en el worktree del **Run**, con el punto fijo y el issue como spec, junto con sus [preguntas y respuestas](#preguntas-y-respuestas) si las hay, salvo en un **Resume** que [retoma un review sin terminar](#un-resume-que-retoma-el-review). Sus **Findings** traen `axis` (`standards` o `spec`), `file`, `line` opcional, `summary` y `suggestion`, sin severidad. Un **Attempt** del **Reviewer** falla por `side_effect` si cambia `HEAD` o la rama, o si deja el worktree sucio; el siguiente arranca de un worktree recreado.
4. Si hay **Findings**, los publica en el PR (ver abajo) y después invoca al **Implementer** con todos ellos en la **Failure** `findings`, con sus propios **Attempts** (`attempts.review`) y el **Gate** del ticket, que se agotan y frenan igual que en la implementación.
5. Commitea con `Refs #<n>`, `Factory-Run: <n>`, `Factory-Review: done` y un `Behavior-Change:` por cada **Behavior Change** de las correcciones (vacío si no hubo **Findings**) y pushea.

Hay una sola ronda: después de corregir no se vuelve a revisar. Si el **Implementer** de la ronda devuelve `open_question`, la pregunta va al issue, `ready-for-agent` pasa a `needs-info`, el PR queda en draft y no se commitea ninguna corrección de esa ronda.

### Los **Findings** en el PR

Apenas acepta el **Report** del **Reviewer**, y antes de invocar al **Implementer**, el **Driver** publica los **Findings** en un comentario del PR del **Run**, igual en un **Direct Run** que en un **Run** con **Breakdown**. Los publica el **Driver**, nunca el **Reviewer**, y solo si hay **Findings**: sin ellos no hay comentario, y un **Attempt** fallido del **Reviewer** no publica nada.

Es un comentario por cada **Resume** que invoca al **Reviewer**, con el marcador `<!-- factory:review-findings resume=<r> -->`: si un **Resume** repite el review, su comentario se suma al anterior, sin reemplazarlo. Debajo del marcador lleva un bloque oculto, `<!-- factory:review-findings-data … -->`, con un JSON de los **Findings** completos (`axis`, `file`, `line`, `summary` y `suggestion`, sin recortes) y el commit revisado, que es lo que lee un **Resume** que [retoma el review](#un-resume-que-retoma-el-review). El JSON escapa `<`, `>` y `&`, así que ningún texto de un **Finding** cierra el comentario HTML. Después tiene una lista numerada, separada por eje (un eje sin **Findings** no lleva título), con el archivo, la línea si la hay, el resumen y la sugerencia, y un estado para toda la lista, que el **Driver** actualiza en el mismo comentario:

- «corrección pendiente», al publicarlo;
- «corregidos en `<commit>`», con el resumen del **Implementer**, después del push;
- «sin corregir: el **Run** frenó por `<causa>`», con la misma causa que la salida del [**Run Summary**](#run-summary) (por ejemplo, `gate` (`make check`) en review), si el **Stage** de review frena después de publicarlo. El detalle del error queda en la terminal y en el [log](#log).

```markdown
<!-- factory:review-findings resume=0 -->
<!-- factory:review-findings-data
{"commit":"<commit revisado>","findings":[…]}
-->
## Findings del Reviewer

Estado: corregidos en abc1234. <resumen del Implementer>

### Standards

1. `driver/pr.go:42`: <qué está mal>
   Sugerencia: <cómo corregirlo>

### Spec

2. `driver/pr_test.go`: <qué está mal>
   Sugerencia: <cómo corregirlo>
```

No hay estado por **Finding**: el **Report** del **Implementer** trae un resumen general. Publicar los **Findings** nunca es un **Gate**: si el comentario no se puede crear o actualizar, o supera los 65536 caracteres que acepta GitHub (no se corta ni se divide), el **Driver** deja un aviso en el [**Run Summary**](#run-summary) y el **Run** sigue igual. Si el proceso muere antes de actualizar el estado, el comentario queda en «corrección pendiente» hasta que un **Resume** retome ese review: lo que dice si la corrección se hizo es el commit con `Factory-Review: done`.

### Un **Resume** que retoma el review

Si el **Run** frenó en la ronda de corrección (`open_question`, **Gate** agotado, **Report** fuera de schema, timeout o cualquier otro freno), el commit con `Factory-Review: done` no llegó a la rama y los **Findings** ya están en el PR. El **Resume** que llega al Stage de review no vuelve a invocar al **Reviewer**:

1. Lee el comentario de **Findings** del **Resume** anterior más reciente que publicó uno, y su bloque oculto.
2. Si el commit guardado es el `HEAD` de la rama del **Run**, invoca al **Implementer** con esos **Findings** en la **Failure** `findings`, igual que la primera vez, y sigue el review desde ahí: commit con `Factory-Review: done`, push y Stage de PR.
3. Actualiza ese mismo comentario, con su marcador original, sin crear otro: pasa a «corrección pendiente» y termina en «corregidos en `<commit>`» o en «sin corregir», como cualquier review.

El **Reviewer** corre como siempre si no hay comentario de **Findings** (el freno fue antes de publicarlos, durante el review o no se pudieron publicar), si su bloque oculto falta o no se puede leer, si GitHub no deja leerlo (con un aviso en el [**Run Summary**](#run-summary)) o si la rama tiene otro `HEAD`, por ejemplo un commit del HumanEngineer. El **Driver** sigue sin leer `.factory/` para decidir: los **Findings** salen del PR.

El **Resume** que retoma el review no vuelve a registrar los **Findings** en el **Run Summary**: cada uno cuenta una vez, en el **Resume** que lo produjo. Su ronda de corrección sí suma a las rondas de corrección.

## Stage de PR

Después del review, el **Driver**:

1. Invoca al **PR Writer** ([`roles/pr_writer/`](roles/pr_writer)) en el worktree del **Run**, con el issue, el punto fijo (para que lea el diff con `git diff`) y los trailers `Behavior-Change:` del **Run Ledger** ([Resume](#resume)), que el **Driver** lee de git: los de un commit sin `Factory-Run: <n>`, como uno humano en la rama del PR, no llegan. Su **Report** trae `title`, que el schema valida contra el formato Conventional Commits, y `summary`, `evidence` y `merge_danger` en markdown. Un **Attempt** del **PR Writer** falla por `side_effect` si cambia `HEAD` o la rama o si deja el worktree sucio, igual que el **Reviewer**. Sus **Attempts** son los de `attempts.pr`.
2. Corre el **Gate** del ticket una última vez (logs en `.factory/issue-<n>/pr/gate/`).
3. Pone el título y arma el cuerpo del PR con los títulos `## Summary`, `## Evidence` y `## Merge Danger`, cada uno una sola vez: si un texto del **PR Writer** empieza con su propio título, el **Driver** lo saca y conserva el resto, incluidos sus subtítulos. Al final de la Evidence, el **Driver** agrega el resultado del **Gate** final: con el **Gate** en verde, dice que `make factory-gate` quedó en verde; en rojo, dice que está en rojo y que falló `make factory-gate`, sin afirmar que esté en verde. El **PR Writer** no dice nada del **Gate**: su Evidence cuenta qué prueba el diff. Cierran el cuerpo las líneas `Closes` (`Closes #<n>` en un **Direct Run**; una por ticket y otra para el issue en un **Run** con **Breakdown**), que regenera el **Driver**.
4. Con el **Gate** final en rojo, el **Run** frena con el PR en draft. En verde, marca el PR listo para review, sin esperar a CI.
5. Borra el worktree.

## Resume

Volver a correr `make factory ISSUE=<n>` en cualquier punto es un **Resume**: el **Driver** no guarda estado propio, sino que recalcula el **Run** desde GitHub y desde el **Run Ledger** en cada arranque y saltea los **Stages** que ya dejaron su marca. El **Run Ledger** son los commits del **Driver** en la rama del **Run** en el remoto, desde la rama base: los de asunto `Refs #<x>` con `Factory-Run: <n>`. Un commit sin `Factory-Run: <n>`, como uno humano o uno de otro **Run**, no cuenta, y tampoco sus `Behavior-Change:`.

| **Stage** | Se saltea si |
| --- | --- |
| Implementación | el **Run Ledger** tiene un commit `Refs #<n>` sin `Factory-Review`. |
| Review | el **Run Ledger** tiene un commit `Refs #<n>` con `Factory-Review: done`. Sin él, si el PR tiene los **Findings** de un review sin terminar sobre el mismo `HEAD`, se saltea solo el **Reviewer**: el **Resume** [corrige esos **Findings**](#un-resume-que-retoma-el-review). |
| PR | el PR de la rama está listo para review. Sobre un PR ya listo, el **Driver** termina con exit code 0 sin hacer nada: no invoca agentes, no commitea ni publica. |

En un **Run** con **Breakdown**, además:

| **Stage** | Se saltea si |
| --- | --- |
| Publicación | el issue tiene el comentario `<!-- factory:breakdown-published -->`. Sin él, el **Resume** completa una publicación cortada: crea solo los tickets sin sub-issue con su marcador y agrega solo las dependencias que faltan. |
| Implementación e integración de un ticket | el **Run Ledger** tiene algún commit `Refs #<t>`: el ticket está hecho y no se vuelve a correr. |
| Ticket en `needs-info` | siempre, mientras no vuelva a tener `ready-for-agent`: no entra en la frontera, y los que dependen de él siguen bloqueados. |
| Review | el **Run Ledger** tiene el commit `Refs #<n>` con `Factory-Review: done`. Sin él, el **Reviewer** se saltea igual que en un **Direct Run** si el PR tiene los **Findings** de un review sin terminar sobre el mismo `HEAD`. |

En cada arranque el worktree se recrea desde la rama del remoto (`origin/factory/issue-<n>`, o `origin/<base>` si la rama todavía no existe), y el de cada ticket desde la punta de esa rama: lo que quedó en el worktree de un **Run** frenado, incluidos commits locales sin pushear, se descarta. Un ticket que no llegó a integrarse vuelve a correr desde cero.

Cómo retomar según la causa del freno:

- Falla `runtime` que frena sin reintentar: corregí la config del **Driver** (`factory.json` en la raíz del repo cliente: ejecutable, modelo, effort) o el adapter según el error del runtime que trae el mensaje y volvé a correr el comando.
- **Gate** agotado, `blocked`, timeout, **Report** fuera de schema, `runtime` agotado, `conflict` agotado o efecto lateral prohibido: revisá el worktree y la auditoría que dejó el **Run**, destrabá la causa y volvé a correr el comando. Los tickets ya hechos no se repiten.
- `open_question` en un **Direct Run** o en las correcciones del review: contestá la pregunta con un comentario en el issue, cambiá `needs-info` por `ready-for-agent` y volvé a correr el comando. La respuesta llega al [**Brief**](#preguntas-y-respuestas). Tras un freno en las correcciones, el **Resume** corrige los **Findings** ya publicados en el PR sin volver a invocar al **Reviewer**, salvo que hayas subido un commit a la rama.
- Tickets en `needs-info`: contestá con un comentario las preguntas de cada sub-issue (si ya hay PR en draft, su sección «Preguntas abiertas» lista esos tickets), volveles a poner `ready-for-agent` y volvé a correr el comando. Cada respuesta va en el mismo sub-issue que la pregunta, y llega al [**Brief**](#preguntas-y-respuestas). El **Run** retoma desde los tickets que faltan.
- Ticket sin `ready-for-agent` o bloqueado por un issue de afuera del **Run**: poné la etiqueta o cerrá el bloqueante y volvé a correr el comando.
- Preflight frenado porque el issue del **Run** está bloqueado por un issue abierto: cerrá cada bloqueante que lista el mensaje, o sacá la dependencia en GitHub, y volvé a correr el comando. El chequeo es el mismo en cada arranque, sin caso especial para un **Resume**.
- Preflight frenado porque la base no cumple el [Contrato del cliente](#contrato-del-cliente): corré `make factory-doctor`, arreglá lo que falte, llevalo a la base y volvé a correr el comando.
- **Run** interrumpido, porque el **Driver** murió sin llegar a salir: volvé a correr el comando en el worktree que muestra el **Dashboard**.
- PR listo para review: no hay nada que retomar; revisá el PR en GitHub y mergealo.
- Publicación cortada: volvé a correr el comando desde el mismo checkout, con `tickets.json` en su lugar. Si lo borraste, restauralo o volvé a correr `/to-tickets <n>` con los mismos `id`: sin él, el **Driver** frena si ya hay sub-issues publicados, y si no llegó a crear ninguno corre el issue como **Direct Run**.

Un **Resume** funciona igual con `.factory/` borrada, salvo una publicación cortada, que necesita `tickets.json`: fuera de eso, el **Driver** nunca la lee para decidir.

### Preguntas y respuestas

Una `open_question` se contesta con un comentario en el issue donde quedó la pregunta: el del **Run**, o el sub-issue del ticket. No hace falta editar el cuerpo. El **Brief** lleva las preguntas y las respuestas en una sección «Preguntas y respuestas», que solo aparece si hay alguna y que dice que una respuesta completa el spec y prevalece si contradice el cuerpo.

**Qué comentarios entran.** El comentario del **Driver** con las preguntas empieza con el marcador `<!-- factory:open-question -->`. Desde el primero con ese marcador entran, en orden, todas las preguntas y todo comentario posterior que no empiece con un marcador de la factory. Lo comentado antes de la primera pregunta no entra, y el [**Run Summary**](#run-summary) tampoco. Las preguntas que publicó un **Driver** anterior, sin el marcador, no se reconocen.

**De quién.** Solo los de un autor con permisos en el repo: los que GitHub informa como `OWNER`, `MEMBER` o `COLLABORATOR`. Cualquier otro comentario posterior a la primera pregunta se omite, con un aviso `WARN` en el [log](#log) que nombra a su autor.

**Qué recibe cada Role:**

| Quién | Qué recibe |
| --- | --- |
| Los tres **Roles** en un **Direct Run** | Lo del issue. |
| El **Implementer** de un ticket, en su implementación y en su integración | Lo del ticket y lo del issue padre, nunca lo de otro ticket. |
| El **Reviewer**, el **PR Writer** y el **Implementer** de las correcciones del review, con **Breakdown** | Lo del issue padre y lo de todos sus tickets, separado por issue. |

El **Driver** lee los comentarios de cada issue una vez por arranque: una respuesta que llega con el **Run** en curso puede no entrar hasta el próximo **Resume**. Si no los puede leer, el **Run** frena antes de invocar al **Atomic Agent**; volvé a correr el comando.

## Run Summary

Un único comentario en el issue, con el marcador `<!-- factory:run-summary -->`, un bloque legible y un JSON embebido. Registra el modo (**Direct Run** o **Breakdown**, con los tickets publicados), cada **Attempt** con su número de **Resume** (0 en la primera invocación, el de su carpeta `attempts/resume-<r>/`), su resultado y su causa (y su ticket, en los **Attempts** de implementación e integración de un **Run** con **Breakdown**), las preguntas abiertas del **Implementer** de cada ticket, los **Findings** por eje, las rondas de corrección, cada **Finding** del **Reviewer** en el campo `review_findings` del JSON (con `resume`, `axis`, `file`, `line` si la hay y `summary`; la sugerencia va solo en el [comentario del PR](#los-findings-en-el-pr)), los tokens por **Role**, con el modelo y el runtime, la cantidad de **Resumes**, cada salida con su **Stage** y su causa (`pr_ready`, `blocked`, `open_question`, `runtime` cuando una falla del runtime frena sin reintentar, la causa del último **Attempt** de un **Stage** agotado o `error`), con el target `factory-gate` cuando la causa es `gate`, y el tiempo de reloj desde el primer arranque hasta el PR listo (`null` hasta entonces).

Los tokens de entrada van separados en tres, porque se cobran muy distinto: los nuevos (`uncached_input`), los que escriben el cache (`cache_write`) y los que se leen del cache (`cache_read`); la salida va en `output`. Un **Atomic Agent** que trabaja muchos turnos vuelve a mandar el contexto entero en cada uno, y casi todo sale del cache, así que el desglose dice si un **Run** caro lo fue por trabajo nuevo o por releer el mismo contexto. No se guarda un total de entrada: quien lo necesite lo calcula. Cada fila suma cada campo por separado sobre los **Attempts** del **Role**, y la tabla del bloque legible tiene las columnas Role, Runtime, Modelo, Nuevos, Escritura de cache, Lectura de cache y Salida, con `null` donde falta el dato. Un runtime que no separa el cache registra toda la entrada como nuevos y los dos campos de cache en `null`, con un aviso que dice el **Attempt** y su **Resume**.

Se acumula entre **Resumes**: el **Driver** lee el comentario anterior solo para sumarle la medición, nunca para decidir un **Stage**. Si no lo puede leer, avisa y la medición arranca de cero, salvo el número de **Resume**, que sigue al de las carpetas de `attempts/`. Un **Run Summary** de un **Driver** anterior, sin el número de **Resume** de cada **Attempt**, se lee igual y esos **Attempts** quedan con 0; uno sin `review_findings` se lee, sin avisos, como una lista vacía. Uno que sumaba toda la entrada en `input`, sin `uncached_input`, se lee con los tres campos de entrada en `null` y la salida como está, con un aviso que dice que el **Run Summary** anterior no separaba el cache: los tokens de entrada de ese **Run** quedan incompletos y no se reconstruyen desde `.factory/`. Si el runtime no informa los tokens, quedan en `null` con un aviso que dice el **Attempt** y su **Resume**. Si el comentario no se puede publicar, el **Driver** avisa y el **Run** sigue: la medición nunca es un **Gate**. Cada aviso del **Run Summary** sale además en el [log](#log) con nivel `WARN`.

## `.factory/`

Carpeta local, ignorada por git, para auditoría. `tickets.json` es la única entrada que el **Driver** lee de ahí: junto con los sub-issues del issue, decide si corre con **Breakdown** y, mientras la publicación no termine, qué tickets publicar. Todo lo demás lo escribe el **Driver** y nunca lo lee para decidir. Fuera de una publicación cortada, se puede borrar en cualquier momento sin cambiar el resultado de un **Resume**.

Cada invocación del **Driver** escribe su auditoría en carpetas propias: ninguna pisa la de otra. Las excepciones son `driver.log`, el [log](#log) del issue, al que cada invocación agrega sus líneas al final sin borrar las anteriores, y `driver.lock`, el [bloqueo](#log) que cada invocación toma mientras corre, sin escribir nada adentro.

- Los **Attempts**, el **Gate** después del merge y el **Gate** final van a `attempts/resume-<r>/`, donde `<r>` es el número de **Resume** de la invocación. El número es el siguiente a la cantidad de **Resumes** del **Run Summary** anterior, o 0 si no hay uno; si esa carpeta ya existe (por ejemplo, porque el **Run Summary** anterior no se pudo leer), el **Driver** toma el primer número siguiente cuya carpeta no exista. El **Run Summary** registra ese número en cada **Attempt**. La numeración de los **Attempts** vuelve a 1 en cada **Resume**: la carpeta es lo que separa los de cada invocación.
- El preflight corre antes de leer el **Run Summary**, así que no sabe su número de **Resume**: sus logs van a `preflight/<k>/`, con `<k>` el primer número desde 1 cuya carpeta no exista. Cuenta todos los arranques, también los que frenan en el preflight, así que no coincide con el número de **Resume**.

Para elegir la carpeta, el **Driver** solo mira qué carpetas existen, nunca lo que tienen.

Las rutas de este árbol, las ramas y los worktrees los nombra un solo paquete, [`workspace`](workspace/workspace.go), que leen el **Driver** y el **Dashboard**: cambiar el layout es cambiar ese paquete. La carpeta de un **Attempt** se pide con los mismos atributos de sus líneas del [log](#log) (`stage`, `role`, `ticket`, `attempt` y `resume`), así que quien lee el log llega a la carpeta sin conocer la regla de sus nombres.

```
.factory/issue-<n>/
├── tickets.json                    # el Breakdown local que escribe /to-tickets
├── driver.log                      # el log del Driver, acumulado entre arranques
├── driver.lock                     # el bloqueo que el Driver mantiene tomado mientras corre
├── preflight/<k>/factory-gate.log  # el Gate sobre la base de cada arranque (1 el primero)
├── worktrees/
│   ├── run/                        # el worktree del Run (se borra con el PR listo)
│   ├── preflight/                  # el worktree de la base durante el preflight (se borra al terminarlo)
│   └── ticket-<t>/                 # el worktree de cada ticket (se borra al integrarlo)
└── attempts/
    └── resume-<r>/                     # los Attempts de la invocación del Resume <r> (0 la primera)
        ├── implementation-<k>/         # cada Attempt del Implementer de un Direct Run
        │   ├── brief.md                # el Brief del Attempt
        │   ├── events.jsonl            # el transcript en vivo del Attempt
        │   ├── report.json             # el Report crudo
        │   ├── tokens.json             # los tokens, o null
        │   └── gate/factory-gate.log   # el Gate del ticket
        ├── ticket-<t>-<k>/             # cada Attempt del Implementer del ticket <t>
        ├── ticket-<t>-merge/gate/      # el Gate del ticket <t> después del merge sin conflictos
        ├── ticket-<t>-integration-<k>/ # cada Attempt de la integración del ticket <t>
        ├── review-reviewer-<k>/        # cada Attempt del Reviewer (sin Gate)
        ├── review-implementer-<k>/     # cada Attempt de la ronda de correcciones
        ├── pr-pr_writer-<k>/           # cada Attempt del PR Writer (sin Gate)
        └── pr/gate/factory-gate.log    # el Gate final
```

## Dashboard

Desde la raíz del repo:

```bash
make factory-dashboard
```

Abre el **Dashboard**, una página local con los **Runs** que hay en la `.factory/` de cada worktree del repo, así un **Run** lanzado desde otro worktree también aparece. Es un programa aparte del **Driver** ([`cmd/dashboard`](cmd/dashboard)), con la página (HTML, CSS y JavaScript simples, las fuentes y el monograma) incluida en el binario: corre desde el código fuente con `go run`, sin paso de compilación ni Node. Como los otros targets de [`factory.mk`](factory.mk), necesita Go y, si falta, lo dice. La dirección sale en la terminal, el navegador la abre solo cuando el sistema sabe cómo (`open` en macOS, `xdg-open` en Linux) y `Ctrl+C` lo cierra. No forma parte de `make check`.

Solo mira: no lanza ni frena **Runs**, no cambia etiquetas ni escribe en GitHub, y no escribe en ningún lado, ni siquiera en `.factory/`. Relee `.factory/` cada vez que la página pide la lista, y la página la pide cada dos segundos.

Los worktrees salen de `git worktree list`, sin config: da lo mismo desde cuál se abra. Si `git` no los puede listar, el **Dashboard** lee solo la `.factory/` del checkout. Un worktree sin `.factory/`, o que ya no existe en el disco, no aporta filas y no rompe la lista.

También lee GitHub con `gh`, en el repo y la rama base de `factory.json`, igual que el **Driver** y `factory-doctor`. Lo consulta una vez por minuto, y el botón «Consultar GitHub» lo fuerza en el momento. Si `gh` falla, la lista sigue con lo local y con el último dato que tenía de GitHub, y dice el error y de cuándo es ese dato. Si falta `factory.json` o el **Driver** lo rechazaría, la página muestra solo lo local y sugiere `make factory-doctor`.

Hay una fila por issue con carpeta `issue-<n>` en alguna `.factory/`, con el issue, el estado de su **Run**, el worktree, la hora de la última línea de `driver.log` y su mensaje. Si el issue tiene carpeta en varios worktrees, la fila muestra el que tiene el **Run** en curso o, si no hay ninguno, el de actividad más reciente, con `+<cantidad>` de los otros, que quedan en un selector dentro del detalle. Se suma una fila por cada issue abierto con `ready-for-agent` o `needs-info` que todavía no tiene carpeta, con «sin carpeta» en la columna del worktree, salvo los sub-issues de un **Run** con **Breakdown** de la lista: esos tickets se ven en el detalle de su issue. El estado sale del [bloqueo y del log](#log) y de GitHub:

| Estado | Cuándo |
| --- | --- |
| necesita respuesta | el issue, o un ticket abierto de su **Breakdown**, está en `needs-info` y su **Driver** no tiene tomado `driver.lock`. |
| frenado | la última línea del log es la del **Run** que frenó (`el Run del issue #<n> frenó: …`, nivel `ERROR`). |
| interrumpido | nadie tiene tomado `driver.lock` y el último arranque del log no tiene salida: su última línea no es la de un freno ni la del PR listo. |
| en curso | un **Driver** tiene tomado `driver.lock`, diga lo que diga el log o GitHub. |
| sin datos | falta `driver.log`, está vacío, no se puede leer o ninguna de sus líneas tiene el formato del log, y GitHub no dice nada que lo complete. |
| listo | el issue está abierto con `ready-for-agent` y no tiene carpeta, o su carpeta está «sin datos». |
| PR listo | la última línea del log es la del PR listo para review o, si el log no dice nada, GitHub tiene abierto y fuera de borrador el PR de la rama `factory/issue-<n>` contra la rama base. |
| mergeado | GitHub tiene mergeado el PR de la rama `factory/issue-<n>` contra la rama base, salvo que el **Driver** esté en curso. |

La lista va por urgencia, en el orden de la tabla: primero lo que necesita al HumanEngineer (necesita respuesta, frenado e interrumpido), después lo que corre, lo que espera y al final lo terminado. Dentro de un mismo estado, primero el de actividad más reciente. Una carpeta vieja, o a la que le faltan archivos, aparece con «sin datos» en lo que falte, y una que no se puede leer no rompe la página.

El número de cada fila abre el detalle del issue (`/issues/<n>`), que se relee igual que la lista y consulta GitHub con la misma cadencia y su propio botón. Muestra el worktree (con un selector que abre el detalle en cada uno de los otros, con su estado, si hay varios), si el bloqueo está tomado, el log del último arranque y los tickets del **Run**: los sub-issues del issue en el orden de GitHub, o el propio issue en un **Direct Run**, cada uno con su id local del **Breakdown**, los issues que lo bloquean, los commits `Refs #<t>` con `Factory-Run: <n>` del **Run Ledger** de la rama del **Run** (`origin/factory/issue-<n>`, o la local si no hay remota), desde la rama base de `factory.json`, y su estado:

| Estado | Cuándo |
| --- | --- |
| integrado | la rama del **Run** tiene su commit `Refs #<t>` con `Factory-Run: <n>`. En un **Direct Run**, además, el **Run** no está en curso, frenado ni interrumpido: hasta el PR listo, su commit no lo termina. |
| necesita respuesta | está en `needs-info`. |
| en curso | el **Driver** tiene tomado el bloqueo y, en el último arranque, el ticket tiene un **Attempt** o un **Gate** empezado y sin terminar, o, en un **Direct Run**, cualquier **Attempt**. Dice quién trabaja: el **Role** del **Atomic Agent** o el **Gate**. |
| esperando integración | en un **Breakdown**, el **Driver** tiene tomado el bloqueo y el último **Attempt** de implementación del ticket terminó bien. |
| frenado | nadie tiene tomado el bloqueo y el ticket tuvo un **Attempt** en el último arranque o, en un **Direct Run**, el **Run** frenó o se interrumpió. |
| bloqueado | uno de los issues que lo bloquean no está integrado ni cerrado. |
| listo | ninguno de los anteriores. |

Sin GitHub, los tickets de un **Breakdown** no se conocen y el detalle lo dice. Cuando el **Run** necesita al HumanEngineer, el detalle muestra el próximo paso según la causa, con el mismo texto que [Resume](#resume): el link a cada pregunta en `needs-info`; `make factory-doctor` si el preflight frenó por el contrato; y el link al PR si está listo para review. En cualquier otro freno, o en una interrupción, va `make factory ISSUE=<n>` precedido de `cd` al worktree del **Run**, listo para copiar, con el texto de su causa: la falla `runtime` que frena sin reintentar, el ticket sin `ready-for-agent` o bloqueado por un issue de afuera del **Run**, y la publicación cortada se reconocen por el mensaje de la salida del log; el resto tiene el texto del **Gate** agotado.

El detalle también tiene la línea de tiempo del **Run**: cada **Resume** con sus **Attempts** en el orden en que empezaron según el log (los que no tienen líneas van después, por **Stage**, ticket, **Role** y número), cada uno con su **Stage**, su **Role**, su ticket, su resultado y su causa (del log o, si falta, del [**Run Summary**](#run-summary)), su tiempo (del log) y sus tokens (de su `tokens.json`): nuevos, escritura de cache, lectura de cache y salida, como en el [**Run Summary**](#run-summary). Un `tokens.json` de un **Driver** anterior, con toda la entrada en `input`, muestra «sin datos» en los tres de entrada y la salida como está. Los dos **Gates** que corren fuera de un **Attempt**, el que sigue al merge de un ticket y el final antes del PR, tienen su propia fila, sin **Role** ni tokens, con su resultado y, si falló, el target como causa. Los **Attempts** salen de las carpetas de `attempts/resume-<r>/` y de las líneas del log; un dato que falta, o un `tokens.json` en `null`, se muestra como «sin datos». Antes de cada **Attempt** que recibe en su **Brief** lo que devolvió otro **Atomic Agent**, una flecha muestra el pase, y al hacer clic se ve lo que pasó:

- Antes del primer **Attempt** de la ronda de correcciones, el de los **Findings**, por ejemplo «Reviewer → 5 Findings → Implementer», con cada **Finding**, su eje, su archivo y su resumen, del `report.json` del **Reviewer** o, si no se puede leer, del campo `review_findings` del **Run Summary**.
- Antes del **Attempt** que sigue a uno que falló, el **Report** del que falló, campo por campo, si dejó `report.json`.
- Antes del primer **Attempt** de la integración de un ticket, por `conflict` o por el **Gate** en rojo, el **Report** de su implementación.
- Antes del primer **Attempt** del **PR Writer**, los **Behavior Changes** de los commits del **Run**, que vienen de los **Reports** de los **Implementers**, leídos de su `brief.md`.

Lo que no se puede leer se muestra como «sin datos». Arriba va el total del **Run**: el tiempo de reloj del **Run Summary** o, hasta el PR listo, el que va de la primera a la última línea del log, y los tokens. El **Driver** escribe el `tokens.json` de un **Attempt** cuando termina y el **Run Summary** recién al salir, así que el total es la suma de los `tokens.json` de cada **Attempt** terminado, seguida de «hasta ahora» mientras uno corre. Si a alguno le falta, como en una carpeta vieja, es la suma de los tokens de cada **Role** del **Run Summary**. Cada uno de los cuatro números se suma por separado y muestra «sin datos» si a algún **Attempt** o **Role** le falta ese dato, sin tocar los demás. Los números entre varios **Runs** quedan para [`make factory-stats`](#estadísticas).

El «Gate» de la fila de un **Gate** fuera de un **Attempt** abre una página con el log de cada target de su `gate/`. El número de cada **Attempt** con carpeta abre su página (`/issues/<n>/attempts/<r>/<carpeta>`), con cuatro pestañas: el **Brief** (`brief.md`); el **Report** (`report.json`) campo por campo, o tal cual si no es JSON; el **Gate**, con el log de cada target de `gate/`; y el transcript (`events.jsonl`). El transcript muestra el texto del **Atomic Agent** completo, cada herramienta como una línea plegada que se abre con un clic, con lo que recibió y lo que devolvió, y el razonamiento interno del modelo oculto, con un interruptor para verlo. La página lee el transcript por tramos desde donde quedó, así uno de casi 1 MB se abre sin trabarla, y cada dos segundos agrega al final las líneas nuevas: mientras el **Attempt** corre, el transcript se completa solo. Una línea que el runtime todavía está escribiendo espera a la lectura siguiente. Lo que falta en una pestaña se muestra como «sin datos».

Para saber si el **Driver** tiene el bloqueo, el **Dashboard** abre `driver.lock` en solo lectura, sin crearlo, y lo prueba con `flock` sin esperar. Un **Driver** que arranca justo en ese instante lo encuentra tomado y reintenta durante unos 100 ms, así esa prueba no le saca el bloqueo; si sigue tomado, como cuando ya corre otro **Driver**, avisa en el log y sigue sin él. Un **Run** de un **Driver** anterior al bloqueo se ve interrumpido hasta su próximo **Resume**.

El servidor escucha solo en `127.0.0.1`, en un puerto libre, y no tiene contraseña. Rechaza con `403` todo pedido cuyo `Host` no sea el suyo (`127.0.0.1:<puerto>` o `localhost:<puerto>`) o cuyo `Origin`, si lo trae, no sea su propia página, así otro sitio abierto en el navegador no puede leer lo que muestra.

El estilo es el de la marca Soy Lugo en versión consola de developer: solo modo oscuro, filas compactas y la letra de código del sistema operativo para lo técnico. La paleta está copiada del sistema de diseño v0.1 de la marca en [`dashboard/static/dashboard.css`](dashboard/static/dashboard.css), con la nota de dónde sale; Figtree y Bricolage Grotesque van en [`dashboard/static/fonts/`](dashboard/static/fonts) con su licencia OFL. La firma del encabezado, el monograma sl y «factory», vive solo en la plantilla `brand` de [`dashboard/templates/page.html`](dashboard/templates/page.html).

## Estadísticas

Desde la raíz del repo:

```bash
make factory-stats
make factory-stats SINCE=2026-12-08
```

Junta los números de varios **Runs**, que el **Dashboard** muestra de a uno: qué parte de los **Runs** terminados fueron **Autonomous Runs**, qué **Interventions** necesitaron los otros y cuántos tokens cuesta cada PR mergeado. Es un programa aparte del **Driver** ([`cmd/stats`](cmd/stats)) que corre desde el código fuente con `go run`; como los otros targets de [`factory.mk`](factory.mk), necesita Go y, si falta, lo dice. Lee GitHub con `gh`, en el repo de `factory.json`, y git del checkout desde el que corre, y no escribe en ningún lado: ni en GitHub, ni en las ramas o refs de git, ni en `.factory/`. Las **Interventions** se calculan cada vez que se corre. No forma parte de `make check`.

Un **Run** es un issue con un comentario que lleva el marcador del [**Run Summary**](#run-summary) (`<!-- factory:run-summary -->`); si tiene más de uno, vale el primero. Su PR es el de la rama del **Run** (`factory/issue-<n>`), en cualquier estado y contra cualquier base; si hay varios, el más reciente. Cada **Run** queda en uno de tres estados:

| Estado | Cuándo |
| --- | --- |
| sin datos | el JSON del **Run Summary** no se puede leer, el **Run Summary** no registra ninguna salida aunque su PR esté mergeado o cerrado, o no se puede leer su PR, sus commits o su issue. |
| en curso | su PR sigue abierto, o no tiene PR y su issue sigue abierto. |
| terminado | su PR se mergeó o se cerró sin mergear, o su issue se cerró sin PR. |

Las **Interventions** de un **Run** terminado son:

- **Cada Resume** del **Run Summary**. Su tipo es la causa de la salida que lo precede (`open_question`, `blocked`, `gate`, `schema`, etc.): el **Resume** `k` sigue a la salida `k` del arranque anterior. Si no hay una salida registrada antes, el tipo es «causa sin registrar». Una pregunta abierta y el **Resume** que la sigue son una sola **Intervention**, del tipo `open_question`: tres preguntas con sus tres **Resumes** son tres.
- **Cada commit propio** de la rama del PR, del tipo «commit propio»: un commit sin el trailer `Factory-Run:` es de alguien que no es el **Driver**. La excepción es traer la base sin conflictos, que no corrige nada de lo que hizo el **Run**. Un merge trae la base si su segundo padre no es uno de los commits del PR, que son los que no están en la base; un merge sin conflictos de otra rama cuenta. Para saber si un merge tuvo conflictos, el comando rehace el merge de sus dos padres con `git merge-tree --write-tree` y compara el árbol con el del commit: si son iguales, el merge no cuenta; si difieren, porque se resolvió un conflicto o se cambió algo más, cuenta. Los commits del PR son los que GitHub lista para el PR, y git los trae de `refs/pull/<n>/head` de `origin`, porque la rama puede estar borrada; ese fetch no escribe ninguna ref, ni siquiera `FETCH_HEAD`. Si el merge no se puede rehacer, porque git no tiene sus commits, cuenta igual: la lista lo marca «sin verificar» y suma un aviso.
- **El PR cerrado sin mergear**, del tipo «PR cerrado sin mergear».
- **El issue cerrado sin PR**, del tipo «issue cerrado sin PR».

Un **Run** terminado es un **Autonomous Run** si su PR se mergeó y no tiene ninguna **Intervention**.

El costo por PR mergeado se calcula por runtime y por modelo, con las filas de la tabla de tokens del **Run Summary**. Para cada runtime y modelo suma los tokens de todos los **Runs** que lo usaron, en cualquier estado (también los en curso, los que no se mergearon y los **Attempts** fallidos, porque también se pagan), y divide la suma por la cantidad de esos **Runs** con su PR mergeado, redondeando al token. Los tokens nuevos, la escritura de cache, la lectura de cache y la salida van por separado, como en el **Run Summary**, porque se cobran distinto; no hay USD. Si ningún **Run** de un runtime y modelo tiene su PR mergeado, la fila lo dice en vez de dividir. Un **Run** con algún campo de tokens en `null`, o con un **Run Summary** de antes de que se separara el cache (que solo tiene `input`), queda fuera del costo, en la suma y en la cantidad de PRs, pero sigue contando para el porcentaje. Un **Run** cuyo PR no se puede leer queda sin datos, pero sus tokens suman, como los de un PR que no se mergeó.

Imprime, en este orden:

1. Los **Autonomous Runs** sobre los **Runs** terminados, con el porcentaje. Los **Runs** en curso y sin datos no entran en el porcentaje: van aparte, con su cantidad.
2. Las **Interventions** de los **Runs** terminados, contadas por tipo, de la más frecuente a la menos.
3. La tabla del costo por PR mergeado, con una fila por runtime y modelo y la cantidad de PRs mergeados de cada una.
4. Cada **Run** terminado que no es autónomo, por número de issue, con su PR y cada **Intervention** con su tipo, para elegir qué mirar en la **Retro**.
5. Los avisos: primero cada **Run** sin datos, con el motivo; después cuántos **Runs** quedaron fuera del costo y cuáles, con el motivo; y al final cada merge sin verificar, con lo que dijo git.

Con `SINCE=<AAAA-MM-DD>` entran solo los **Runs** que empezaron ese día o después, en UTC como el `started_at` del **Run Summary**, así el resultado no depende de la zona horaria de la máquina; sin `SINCE` entran todos. Un **Run Summary** ilegible no dice cuándo empezó, así que entra siempre, como sin datos. Un `SINCE` con otro formato frena con el mensaje de uso, sin consultar GitHub.

La medición nunca frena por un **Run**: un **Run Summary** ilegible, un PR, sus commits o un issue que no se pueden leer, o un merge que no se puede rehacer, suman un aviso y el comando sigue con el resto. Solo falla si no puede listar los comentarios del repo.
