# Instalar y actualizar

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

## Crear los archivos del cliente

Con la factory ya en `factory/`, desde la raíz del cliente:

```bash
make -f factory/factory.mk factory-init
```

Crea, a partir de [`templates/`](../../templates/), los archivos del [Contrato del cliente](contrato-del-cliente.md#contrato-del-cliente) que todavía no existen, y nombra cada uno. Lo que el cliente tiene que completar lleva la marca `TODO(factory):`:

| Archivo del cliente | Template | Qué completa el cliente |
| --- | --- | --- |
| `Makefile` | [`templates/Makefile`](../../templates/Makefile) | Qué corre `factory-gate`. Hasta que lo completa, `make factory-gate` falla con la marca. |
| `factory.json` | [`templates/factory.json`](../../templates/factory.json) | El repo de GitHub (`github.repo`); el resto trae valores iniciales. |
| `AGENTS.md` | [`templates/AGENTS.md`](../../templates/AGENTS.md) | Qué es el proyecto, sus convenciones y sus comandos de calidad. Ya enlaza la regla de `/to-tickets` y manda a `AUTONOMY.md` para cuándo preguntar. |
| `CODING_STANDARDS.md` | [`templates/CODING_STANDARDS.md`](../../templates/CODING_STANDARDS.md) | La guía de estilo. |
| `GLOSSARY.md` | [`templates/GLOSSARY.md`](../../templates/GLOSSARY.md) | Nada para empezar: un glosario sin términos es válido. |
| `AUTONOMY.md` | [`templates/AUTONOMY.md`](../../templates/AUTONOMY.md) | Nada: es la **Autonomy Policy**, con un texto listo para usar que dice qué decide solo un **Atomic Agent** y qué pregunta. El cliente la ajusta si quiere otro límite. |
| `CLAUDE.md` | [`templates/CLAUDE.md`](../../templates/CLAUDE.md) | Nada: importa `AGENTS.md`. |
| `.gitignore` | [`templates/gitignore`](../../templates/gitignore) | Nada: ignora `.factory/`. |
| `.github/ISSUE_TEMPLATE/factory.yml` | [`templates/issue-form.yml`](../../templates/issue-form.yml) | Nada. Es un formulario de issue de GitHub que arma un spec con la sección *Testing Decisions*; es una ayuda, porque el requisito es la sección en el issue y la comprueba el preflight. |

`factory-init` nunca modifica un archivo existente. Si a uno le falta una línea que la factory necesita, la muestra para que el cliente la pegue:

- en `Makefile`, `include factory/factory.mk`;
- en `.gitignore`, `.factory/`;
- en `AGENTS.md`, el enlace a la [regla de `/to-tickets`](../to-tickets.md) (`factory/docs/to-tickets.md`);
- en `CLAUDE.md`, `@AGENTS.md`.

No habla con GitHub ni commitea, así que correrlo dos veces da el mismo resultado: la segunda vez no crea nada y vuelve a mostrar las líneas que siguen faltando. La marca [`FACTORY_RUN`](uso.md#un-run-no-lanza-otro) no lo frena. No necesita Go, pero si falta lo avisa, porque `make factory` sí lo necesita. Una vez incluido `factory.mk` en el `Makefile`, también se corre como `make factory-init`.

## Comprobar el contrato

Con los archivos del cliente completos, desde su raíz:

```bash
make factory-doctor
```

Comprueba el [Contrato del cliente](contrato-del-cliente.md#contrato-del-cliente), en el checkout y fuera de él, y lista todas las fallas juntas en la misma corrida, cada una con su arreglo. Sale con error si hay alguna y, si no, termina con `factory-doctor: OK`. Los avisos van al final y no lo hacen fallar. Comprueba:

- **Make:** que el `Makefile` incluya `factory/factory.mk` y defina `factory-gate`. Lo averigua leyendo la base de datos de make (`make -p -q`), sin correr `factory-gate` ni ninguna otra receta. Si todavía falta el `include`, se corre como `make -f factory/factory.mk factory-doctor`.
- **Archivos:** que `factory.json` sea válido, que existan los context pointers de `context_pointers`, que exista `AUTONOMY.md` en la raíz aunque `context_pointers` no la nombre (sin revisar su contenido), que `AGENTS.md` enlace la regla de `/to-tickets` (`factory/docs/to-tickets.md`), que `CLAUDE.md` importe `AGENTS.md` (una línea `@AGENTS.md`), que git ignore `.factory/` y que no quede ningún `TODO(factory):` en los archivos del cliente: los que git no ignora, fuera de `factory/`. La marca citada como código, con un backtick justo antes, no cuenta, así la documentación del cliente puede nombrarla. Un archivo que no puede leer, por ejemplo por permisos, es una falla.
- **Git:** que existan el remoto `origin`, la rama base de `github.base_branch` en `origin` (mira `origin/<base>` tal como la conoce el checkout, sin `git fetch`) y una identidad (`user.name` y `user.email`).
- **GitHub:** que exista el `gh` de `github.executable`, que esté autenticado (`gh auth status`) y que el repo de `github.repo` tenga las etiquetas `ready-for-agent` y `needs-info`. Busca cada etiqueta por su nombre con la API GraphQL, así que la encuentra aunque el repo tenga más etiquetas de las que lista `gh label list`. No crea las que faltan: muestra el comando para crearlas (`gh label create <etiqueta> --repo <owner/name>`). Si `gh` falta o no está autenticado, no comprueba las etiquetas.
- **Runtime:** que cada runtime de `runtimes` tenga adapter en la factory (hoy solo `claude`), que exista su CLI y lo que pide su adapter. Un runtime sin adapter es una falla, con el arreglo «sacalo de runtimes en la config»; uno sin CLI no se chequea más allá. El de `claude` lee `claude plugin list --json` en la raíz del repo y exige el plugin `mattpocock-skills` instalado y activo en algún scope. Si está activo en una versión distinta de la que probó la factory (hoy la `1.3.1`), solo avisa. Si hay un `.mcp.json` en la raíz del repo, exige que sea un objeto JSON con un objeto `mcpServers`; si no hay, no avisa nada. El **Driver** no conoce esos formatos: el chequeo es del adapter.

Si `factory.json` es inválido, no comprueba los context pointers salvo `AGENTS.md` (`AUTONOMY.md` sí, porque no sale de la config), la rama base, GitHub ni el runtime, porque salen de la config; los comprueba la próxima corrida. Los chequeos corren sobre cualquier directorio (`go run ./cmd/doctor -dir <checkout> -config <config>`), no solo sobre el checkout. Con GitHub solo lee: no escribe nada. La marca [`FACTORY_RUN`](uso.md#un-run-no-lanza-otro) no lo frena. Como corre desde el código fuente, necesita Go; si falta, lo dice.

`make factory` corre los mismos chequeos en su [preflight](preflight.md#preflight), cada uno una vez, partidos en dos mitades: los del entorno (GitHub y el adapter y el CLI de cada runtime) al principio, antes de leer el issue, y los del directorio (make, archivos, git y lo que pide el adapter de cada runtime) sobre la base del **Run** y no sobre el checkout. `factory-doctor` sirve para corregir antes de commitear, y el preflight frena un **Run** cuyo entorno o cuya base no cumple el contrato.

## Actualizar un cliente

Después del `deploy`, `make factory-doctor` dice qué requisito nuevo del contrato le falta al cliente, con su arreglo. Casi siempre alcanza con `make factory-init`, que crea los archivos nuevos sin tocar los que ya existen, y un commit en la rama base.

- **`AUTONOMY.md`.** Desde la `0.4.0`, que suma la **Autonomy Policy** ([ADR 0008](../adr/0008-autonomy-policy.md)), el contrato la exige en la raíz. `factory-init` la crea desde el template, lista para usar; se commitea en la rama base. Si el `CODING_STANDARDS.md` del cliente tiene una sección «Cuándo preguntar», conviene moverla a `AUTONOMY.md`, que es donde la factory la busca ahora. Nada lo chequea ni lo avisa: mientras tanto, esa sección sigue valiendo como un context pointer más, y si dos reglas dicen cuándo preguntar gana la más estricta.

Un **Run** que quedó abierto antes de actualizar frena en el preflight de su **Resume** mientras su rama no tenga el requisito nuevo, porque el preflight mira la rama del **Run** y no la base (ver [Preflight](preflight.md#preflight)). Se arregla llevando la rama base a la rama del **Run**, con un merge, y volviendo a correr `make factory ISSUE=<n>`.

## Versión

[`VERSION`](../../VERSION) tiene la versión de la factory, que empezó en `0.1.0`. Nada la sube sola: quien cambia la factory la sube a mano, editando el archivo en el mismo PR del cambio, así cada versión que llega a un cliente tiene su número. Un cliente sabe qué versión tiene leyendo su `factory/VERSION`.
