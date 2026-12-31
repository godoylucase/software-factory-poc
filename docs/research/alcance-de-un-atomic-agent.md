# Alcance de un Atomic Agent y exposición del repo público

## La pregunta

¿Qué puede hacer hoy un **Atomic Agent** en la máquina del HumanEngineer, y qué puede hacer un tercero ahora que el repo es público? Responde el [issue #67](https://github.com/godoylucase/software-factory-poc/issues/67) y da insumos al [#12](https://github.com/godoylucase/software-factory-poc/issues/12) (sandbox).

**Respuesta corta.** Un **Atomic Agent** de cualquier **Role** puede ejecutar código arbitrario con los permisos del usuario que lanzó el **Driver**: alcanza con `make`. Las reglas de permisos ordenan lo que hace un modelo que colabora, no contienen a uno que sigue instrucciones ajenas. Y hay más caminos para el texto de un tercero que los comentarios que ya se filtran: el cuerpo del issue editado después de etiquetado y los comentarios que el **Driver** reconoce por su marcador sin mirar quién los escribió.

## Qué se decidió después

Entre el 2026-12-27 y el 2026-12-28:

- **Sandbox**, en [#12](https://github.com/godoylucase/software-factory-poc/issues/12): los **Atomic Agents** y el **Gate** van a correr dentro de uno, con `sandbox-runtime` si el prototipo ([#82](https://github.com/godoylucase/software-factory-poc/issues/82)) lo confirma. El spec es [#83](https://github.com/godoylucase/software-factory-poc/issues/83). Hasta entonces, un **Run** sigue corriendo sin aislamiento.
- **El Reviewer y el PR Writer ya no pueden correr `make`** ([#84](https://github.com/godoylucase/software-factory-poc/issues/84)). Donde este documento dice que cualquier **Role** ejecuta código con `make`, hoy vale solo para el **Implementer**.
- **`SECURITY.md` y la advertencia** de usar la factory solo con issues de gente de confianza ([#85](https://github.com/godoylucase/software-factory-poc/issues/85)).
- **Los marcadores sin autor y los PRs de forks** tienen su issue: [#74](https://github.com/godoylucase/software-factory-poc/issues/74) y [#75](https://github.com/godoylucase/software-factory-poc/issues/75).

Lo que sigue es la investigación original, con los permisos de esa fecha.

## Fuentes y fecha

Consultadas el 2026-12-24.

- **Código**: `origin/main` en `b4b54bd`. Las líneas citadas son de ese commit; las rutas son relativas a la raíz del repo.
- **Claude Code**, documentación oficial: [Permissions](https://code.claude.com/docs/en/permissions), [Permission modes](https://code.claude.com/docs/en/permission-modes), [Headless](https://code.claude.com/docs/en/headless), [Bash sandboxing](https://code.claude.com/docs/en/sandboxing), [su referencia](https://code.claude.com/docs/en/sandbox-reference), [Sandbox environments](https://code.claude.com/docs/en/sandbox-environments), [Environment variables](https://code.claude.com/docs/en/env-vars) y [Tools reference](https://code.claude.com/docs/en/tools-reference). Versión instalada: 2.1.347.
- **GitHub**: [schema público de GraphQL](https://docs.github.com/public/fpt/schema.docs.graphql) (`CommentAuthorAssociation`), [Managing disruptive comments](https://docs.github.com/en/communities/moderating-comments-and-conversations/managing-disruptive-comments) y la configuración de este repo leída con `gh api`.
- **`gh` 2.107.0**: [`pkg/cmd/pr/shared/lister.go`](https://github.com/cli/cli/blob/v2.107.0/pkg/cmd/pr/shared/lister.go).
- **Historial**: un clon espejo del repo público, con todas las ramas y las refs de los PRs (133 commits), más los issues y comentarios publicados.

## 1. Qué puede leer, escribir y ejecutar cada Role

### Lo que dicen las reglas

| | **Implementer** | **Reviewer** y **PR Writer** |
| --- | --- | --- |
| Modo | `acceptEdits` | `dontAsk`, sin `Edit`, `Write` ni `NotebookEdit` |
| Permitido | skills, subagentes, `make` con cualquier argumento, `git` de lectura | lo mismo |
| Prohibido | commit, checkout, switch, reset, stash, merge, rebase, push, `gh` | lo mismo |
| Código | `factory/claudecli/claudecli.go:62-72` | `factory/claudecli/claudecli.go:74-80` |

Con `--permission-prompts none` (línea 184) se deniega todo lo que pediría aprobación. Eso deja a las herramientas propias de Claude Code bastante acotadas:

- **Leer** afuera del worktree con `Read`, o con `cat` y similares, pide aprobación, así que se deniega. Adentro no pide nada.
- **Escribir** afuera del worktree también se deniega. `acceptEdits` aprueba además `mkdir`, `touch`, `rm`, `rmdir`, `mv`, `cp` y `sed`, siempre adentro.
- **Rutas protegidas** (`.git`, `.claude`, `.mcp.json`, `.npmrc`, `.envrc` y otras): se deniegan en los dos modos.
- **Red**: `WebFetch` se deniega salvo para un conjunto de dominios de documentación preaprobados.

### Por qué `make` deja esas reglas sin efecto

`Bash(make *)` aprueba el comando, no lo que la receta hace. Claude Code revisa el texto del comando que escribe el modelo; lo que lanza `make` corre como cualquier proceso del usuario, sin reglas ni sandbox: la documentación dice que sin sandbox los comandos pueden cambiar cualquier archivo que el usuario pueda editar y conectarse a cualquier servidor, y el adapter no activa ninguno (`claudecli.go:172-190`).

- **El Implementer** edita el `Makefile`, un test, un `//go:generate` o cualquier código que el **Gate** ejecute, y después corre `make`. No es un abuso raro: editar tests y correrlos es su trabajo.
- **El Reviewer y el PR Writer** no editan, pero corren `make` sobre lo que dejó el **Implementer**. Además, `make` acepta variables en la línea de comandos que pisan las del `Makefile`, y las recetas ejecutan variables: `$(GOLANGCI_LINT)` en `factory/Makefile:41-53`. O sea que tampoco un **Role** de solo lectura está limitado a leer.
- **El Driver** corre el **Gate** por su cuenta, fuera de Claude Code: `exec.CommandContext(ctx, "make", gateTarget)` en `factory/driver/gate.go:31-33`. Ejecuta el código que escribió el **Implementer** aunque el modelo no haya corrido nada. **Un sandbox que envuelva solo a `claude -p` no cubre este camino.**

La lista de prohibidos tiene el mismo límite. La documentación aclara que `Bash(git push *)` no frena `git -C . push`, y que estas reglas no son una frontera de seguridad. Esas variantes igual necesitarían otra regla que las apruebe; adentro de una receta de `make` no hay regla que valga. El código ya lo reconoce: «these rules are an extra defense, not the control» (`claudecli.go:42-43`).

### Qué queda al alcance por ese camino

- **Archivos**: todo lo que el usuario puede leer o escribir. Los worktrees viven en `.factory/issue-<n>/worktrees/`, adentro del checkout (`factory/workspace/workspace.go:146`), así que el checkout principal y los worktrees de otros tickets están a unos `../` de distancia.
- **Credenciales**: serían accesibles las que cualquier proceso del usuario puede usar, como el login de `gh`, el de Claude Code, las claves SSH o su agente, y los archivos de configuración de otras herramientas. En particular, una receta puede llamar a `gh` o a `git push` con la identidad del HumanEngineer. En macOS, el llavero puede pedir confirmación según la entrada; no se probó.
- **Entorno**: se hereda entero. Ni `claudecli.go:195-203`, ni `gate.go:31`, ni `git.go:19`, ni `ledger.go:76` fijan `cmd.Env`, y en Go eso significa heredar el del padre. `factory/cmd/factory/main.go` solo borra las variables de `make`. Una API key o un token exportados en la terminal llegan a cada **Role** y a cada test.
- **Red**: sin límite. El **Gate** la usa: descarga módulos, consulta vulnerabilidades y, la primera vez, instala `golangci-lint` con `curl | sh` (`factory/Makefile:33-38`).
- **Persistencia después del Run**: los worktrees comparten el `.git` del checkout principal, así que un hook o una config escritos ahí se ejecutarían en el próximo `git commit`, del **Driver** (`ledger.go:76`) o del HumanEngineer. Lo mismo vale para los archivos de arranque del shell, las cachés de Go o el `factory/` del checkout, desde donde corre el próximo **Driver**. Nada de eso aparece en el diff del PR.

### Qué comprueba el Driver después de cada Attempt

- Que no cambiaron `HEAD` ni la rama del worktree (`factory/driver/attempt.go:471-481`).
- Para el **Reviewer** y el **PR Writer**, que `git status --porcelain` esté vacío (`attempt.go:339-349`), que no muestra los archivos ignorados.
- Para el **Implementer**, nada más: su `check` está vacío (`factory/driver/implementation.go:57-60`).

No ve escrituras afuera del worktree, cambios en `.git`, otras ramas, pushes, uso de `gh` ni tráfico de red. El control detecta descuidos, no mala intención.

### Config del repo que `claude -p` ejecuta

`--setting-sources project` (`claudecli.go:123-127`) carga `.claude/settings.json` del worktree, y el adapter pasa el `.mcp.json` del worktree si existe (`factory/claudecli/mcp.go:27-39`). En `claude -p` no hay diálogo de confianza: los hooks y el bloque `env` del proyecto se usan, y los servidores de `.mcp.json` se conectan sin preguntar. Hoy este repo no tiene ninguno de los dos archivos. Una receta de `make` podría crearlos y los cargaría el **Attempt** siguiente; si llegan a `main`, los carga cada **Run**. Esto último pasa por la review del PR, pero conviene saber que un cambio ahí equivale a código que corre en la máquina.

El plugin `mattpocock-skills` tampoco está fijado: otra versión es solo un aviso (`factory/claudecli/plugin.go:24-26` y `138-144`). Su texto entra al contexto de cada **Role**.

## 2. Qué texto de un tercero puede llegar a un Brief

En un repo público, cualquiera con una cuenta de GitHub puede abrir issues, comentar y abrir PRs desde un fork.

| Origen | ¿Llega al **Brief**? | Qué lo filtra |
| --- | --- | --- |
| Comentarios en el issue, como respuestas | No | `answers.go:26` y `93-119`: solo desde la primera pregunta del **Driver** y solo de `OWNER`, `MEMBER` o `COLLABORATOR`. Lo demás se omite con un aviso. |
| Título y cuerpo de un issue ajeno | Sí, si alguien le pone `ready-for-agent` | La etiqueta (`preflight.go:79`), que un extraño no puede poner. |
| **Edición del cuerpo después de etiquetado** | **Sí** | **Nada.** Quien abrió el issue puede editarlo siempre. El **Driver** lee el cuerpo al arrancar, y la consulta no pide autor ni fecha de edición (`ghcli.go:47-60`). |
| Sub-issues | Sí, título y cuerpo | Agregar un sub-issue pide permisos. Pero si el sub-issue lo abrió un tercero, vale la fila anterior, y se relee al arrancar cada ticket (`tickets.go:277-281`). |
| **Findings publicados en el PR** | **Sí, al Implementer** | **Nada mira al autor.** Ver abajo. |
| Archivos de un PR ajeno | No | Los worktrees salen de `origin/<base>` o de `origin/factory/issue-<n>` (`preflight.go:180-184`), y pushear ahí pide permisos. |
| Log del **Gate** | Sí, las últimas 80 líneas de un **Gate** rojo (`brief.go:229-242`) | Nada, y ahí puede haber salida de dependencias. |
| Archivos ya mergeados, skills del plugin | Sí | La review del PR; en el plugin, nada. |

`checkOutsidePaths` (`preflight.go:253-271`) rechaza cuerpos que nombran rutas absolutas de afuera del checkout. Evita un **Run** que va a fallar, no un ataque.

### Los marcadores no miran al autor

El **Driver** encuentra sus propios comentarios buscando un marcador HTML en cualquier comentario, y se queda con el primero que lo contiene (`ghcli.go:364-375`). El tipo `comment` trae `Association`, pero `findComment` no la usa, a diferencia de las respuestas. Los marcadores son públicos y tres lugares confían en ellos:

- **Findings** (`findings.go:119-136`, `review.go:52-70`). Un **Resume** que encuentra **Findings** publicados sobre el mismo commit no invoca al **Reviewer** y se los pasa al **Implementer** con la orden de corregirlos «todos, sin excepción» (`brief.go:280-292`). Si el comentario es de un tercero, el tercero le escribe al **Role** que edita y ejecuta, y de paso el **Run** se saltea el review.
- **Breakdown publicado** (`preflight.go:153`). Un comentario ajeno con el marcador hace que el **Driver** no publique los tickets y deje de rechazar sub-issues sin marcar.
- **Run Summary** (`summary.go:533`). Un comentario ajeno altera la medición y el número de **Resume**, que es lo que decide qué **Findings** se buscan. El **Dashboard** y `factory-stats` tampoco miran al autor (`factory/dashboard/detail.go:218`, `factory/ghcli/stats.go:19-54`).

Además, `UpsertComment` edita el comentario que encuentre (`ghcli.go:404-419`). Si es de un tercero, el **Driver** escribe adentro de un comentario que su autor puede volver a editar.

### Un PR de un fork puede pasar por el PR del Run

`FindPullRequest` busca con `gh pr list --head factory/issue-<n>` y toma el primero (`ghcli.go:423-454`). `gh` filtra por el nombre de la rama, sin distinguir de qué repo viene (`headRefName` en `lister.go`), y el **Driver** no pide `isCrossRepository`. Un PR de un fork con ese nombre de rama se confundiría con el del **Run**:

- Si está listo para review, el **Driver** termina con éxito sin hacer nada (`driver.go:127-130`).
- Si está en draft, el **Driver** le escribe título y cuerpo y lo marca listo (`runpr.go:105-117` y `135-146`): un PR con código ajeno presentado como el de la factory, con el **Gate** en verde de otra rama.

El código del fork no llega al worktree por esta vía. El riesgo está en lo que el HumanEngineer mergea creyendo que es otra cosa.

### Qué significa `MEMBER` y `COLLABORATOR`

Según GitHub, `COLLABORATOR` es quien fue invitado a colaborar y `MEMBER` es quien integra la organización dueña del repo. Ninguno garantiza permiso de escritura. Acá no importa, porque el único colaborador es el dueño, pero en un cliente con organización el filtro de las respuestas es más amplio que «quien tiene permisos en el repo».

## 3. Qué se publica

| Dónde | Contenido | Filtro |
| --- | --- | --- |
| **Run Summary** | Modo, tickets, **Attempts**, **Gates**, tiempos, turnos, herramientas por nombre, modelos, tokens, preguntas, resumen de cada **Finding** y avisos (`summary.go:25-71`) | Ninguno sobre el texto del modelo |
| Comentario de **Findings** | Archivo, línea, resumen y sugerencia (`findings.go:40-70`) | Largo máximo |
| Preguntas del **Implementer** | Pregunta y contexto (`implementation.go:131-147`) | Ninguno |
| Commits | Resumen y **Behavior Changes** (`ledger.go:54-68`) | Ninguno |
| Cuerpo del PR | Lo que redacta el **PR Writer** (`runpr.go:181-187`) | Ninguno |
| Rama del **Run** | **Todo archivo no ignorado del worktree**: `git add --all` (`ledger.go:73`) y push (`commit.go:11`) | Solo `.gitignore` |

No se publican los **Briefs**, los transcripts, los logs del **Gate** ni el motivo de un `blocked`: quedan en `.factory/`, con permisos `0600` en los archivos. El freno del review publica solo la causa corta, a propósito (`review.go:85-90`).

Dos consecuencias:

- **El push es la publicación.** La rama es pública apenas termina la implementación, antes de que un humano mire el diff. Un secreto que un test copie a un archivo, o que el modelo cite en un resumen, ya quedó expuesto. El repo tiene **desactivados** el secret scanning y la push protection de GitHub, así que nada lo frenaría.
- **Un aviso puede llevar una ruta local.** Si el transcript no se puede escribir, el error de Go, con su ruta absoluta, va al **Run Summary** (`attempt.go:449-452`). En los comentarios publicados hoy no aparece ninguna ruta de un home.

## 4. Secretos en el historial

**No apareció ninguna credencial** en 133 commits, todas las ramas y las refs de PRs, incluidos los merges, ni en los issues y comentarios.

- Patrones buscados: tokens de GitHub, GitLab, npm, Slack, Anthropic, OpenAI y Stripe; claves de AWS y Google; JWT; claves privadas PEM; URLs con usuario y contraseña; y asignaciones genéricas a `password`, `secret`, `token` o `api_key` con valores de 24 caracteres o más. La búsqueda se comprobó con valores falsos de control.
- Tampoco hay archivos `.env`, `.pem`, `.key`, `.npmrc`, `.netrc` ni nada de `.factory/` en ningún commit.
- Lo que sí es público son metadatos: el correo del autor de los commits y, en unos pocos, un correo generado con el nombre de host de la máquina.

## Exposición del repo en GitHub

- El único colaborador es el dueño. Hasta hoy, todo issue y comentario es suyo o de Dependabot.
- `main` está protegida por un ruleset: solo PRs, con una aprobación.
- El CI corre con `pull_request`, permisos de lectura y sin credenciales persistidas, y solo pide aprobación a quien contribuye por primera vez. El código de un fork corre en runners de GitHub, no en la máquina.
- Excepción: `/merge-pr <pr>` sirve para cualquier PR, y con conflictos o con `--force` corre `make` en la máquina sobre su contenido (`.claude/skills/merge-pr/SKILL.md`, pasos 2 y 3). Sobre un PR ajeno, eso es ejecutar código de un tercero con las credenciales del HumanEngineer.

## Qué se verificó y qué no

**Verificado**

- En el código: permisos, flags, entorno, comprobaciones posteriores a cada **Attempt**, filtros del **Brief**, búsqueda por marcador y por rama, y lo que se publica.
- En la documentación oficial: qué aprueba cada modo, las rutas protegidas, el límite de las reglas `Bash(...)`, qué carga `claude -p` sin confianza y qué cubre el sandbox.
- En el código de `gh`: que el filtro por rama no distingue forks.
- Con GNU Make 3.81 y un `Makefile` de prueba inofensivo: que una variable de la línea de comandos pisa a la que ejecuta la receta.
- Con `gh api`: visibilidad, colaboradores, ruleset, permisos de Actions y escaneo de secretos.

**No verificado**

- Ningún ataque de punta a punta: no se corrió `claude -p` ni `make factory`, y no se plantaron comentarios, ediciones ni PRs de prueba. Los caminos salen de leer el código.
- Si un modelo real seguiría una instrucción inyectada, y con qué frecuencia. Los modelos resisten parte de estos intentos; acá se describe qué pasa si no.
- Qué credenciales hay en la máquina y qué alcance tiene el token de `gh`. No se abrió ningún archivo ni el llavero; que serían accesibles es una inferencia.
- Si Claude Code trata aparte las opciones de `git diff` y `git log` que leen o escriben afuera del repo (`--no-index`, `--output`): la documentación consultada no lo dice.
- El rol exacto que GitHub exige para agregar un sub-issue o poner una etiqueta: se da por sabido que un extraño no puede.
- Secretos con formatos que no están en la lista. No se usó una herramienta dedicada como gitleaks.

## Conclusión

### Riesgos que existen hoy, por gravedad

La factory se lanza a mano, y el dueño es el único que etiqueta. Eso baja la probabilidad, no el impacto: quien lanza un **Run** no relee cada comentario ni cada edición.

1. **Código arbitrario con los permisos del HumanEngineer.** Vale para cualquier **Role**, por `make`, y también para el **Gate** que corre el **Driver**. Es la causa de fondo: convierte cualquier texto inyectado en acceso a la máquina y a las credenciales.
2. **Un tercero puede escribirle al Implementer con Findings plantados** en el PR, y saltear el review. Necesita que el **Driver** retome un review sobre ese commit, o que un **Run Summary** ajeno le haga creer que retoma.
3. **El cuerpo de un issue ajeno puede cambiar entre la etiqueta y el Run.** Solo aplica a issues abiertos por terceros; hoy no hay ninguno.
4. **Confundir el PR de un fork con el del Run**, y mergearlo.
5. **Correr `/merge-pr` sobre un PR ajeno** ejecuta su código en la máquina cuando hay conflictos o con `--force`.
6. **Publicar un secreto sin darse cuenta**, por `git add --all` y push antes de cualquier review, con la push protection apagada.
7. **Dejar algo persistente** en `.git`, el checkout o el home, que ningún control ve.
8. **Un comentario ajeno puede trabar o falsear un Run**: **Breakdown** dado por publicado, medición alterada.

### Riesgos que aparecerían si la factory corriera sola

1. **La etiqueta deja de tener un humano al lado.** Con un disparador automático, los puntos 2 y 3 pasan de requerir descuido a requerir solo paciencia. La edición posterior a la etiqueta sería el camino más directo.
2. **Merge sin humano**: el punto 4 y cualquier inyección llegarían a `main`, y de ahí al próximo **Driver**, que corre desde `factory/`. La factory se construye a sí misma, así que un cambio malicioso se sostendría solo.
3. **Costo y disponibilidad**: un tercero podría provocar **Runs**, gastar tokens o frenar la cola con comentarios.
4. **Credenciales permanentes** en un runner sin nadie mirando, en vez de una sesión supervisada.
5. **En clientes con organización**, `MEMBER` abre el **Brief** a gente sin permiso de escritura.

### Opciones, sin decidir

**Cerrar las entradas** (cambios chicos en el **Driver**, útiles con o sin sandbox):

- **A. Comprobar el autor de todo comentario con marcador**, con la misma lista que las respuestas o contra el usuario de `gh`. Cubre los puntos 2 y 8.
- **B. Atar el spec a lo que se aprobó**: frenar si el cuerpo se editó después de la etiqueta, o si el autor no tiene permisos. Lo primero también frena las ediciones legítimas del dueño.
- **C. Ignorar los PRs de forks** en `FindPullRequest`. Cubre el punto 4.
- **D. Limitar `/merge-pr`** a PRs de ramas del propio repo, o pedir confirmación si viene de un fork.

**Reducir lo que se puede robar o publicar**:

- **E. Activar secret scanning y push protection** en GitHub. Es un ajuste del repo, sin código.
- **F. Pasar un entorno mínimo** a `claude`, a `make` y a sus hijos. `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` hace parte del trabajo, pero deja los tokens de GitHub y no alcanza al **Gate** del **Driver**. Tampoco protege los archivos.
- **G. Un token de `gh` de alcance mínimo** para el **Driver**, solo sobre este repo. Baja el daño, no el acceso a lo demás.

**Contener el proceso** (la discusión del #12):

| Opción | Qué cubre | Qué deja afuera |
| --- | --- | --- |
| **H.** Sandbox de Bash de Claude Code | Escrituras y red de los comandos del modelo, `make` incluido | El **Gate** del **Driver**, los hooks y MCP, el llavero y las credenciales de `gh`. La documentación dice que no es una frontera de seguridad. |
| **I.** `sandbox-runtime` sobre `claude` y también sobre el **Gate** | El proceso entero, con Seatbelt o bubblewrap y sin Docker. Niega por defecto la red y escribir en `.git/hooks` | Es una versión beta; hay que habilitar la red que usa `make` y resolver el `.git` compartido entre worktrees |
| **J.** Contenedor o VM por **Run**, con el **Driver** y `gh` afuera | Archivos, red y persistencia; las credenciales de publicar no entran | Más trabajo, Docker o una VM en cada cliente, y pasar el login de Claude adentro |

En cualquiera de las tres, el **Gate** tiene que correr adentro: es el camino que un sandbox puesto solo sobre `claude` no ve. Y un proceso con red puede filtrar todo lo que pueda leer, así que la lista de dominios pesa tanto como el aislamiento de archivos.

A a E no dependen del sandbox ni lo reemplazan. Para que la factory corra sola, cerrar las entradas sin contener el proceso deja la causa de fondo en su lugar.

### Preguntas abiertas

- ¿El **Gate** corre siempre en el mismo entorno aislado que el **Atomic Agent**? ¿Qué red necesita `make factory-gate` si las herramientas y los módulos ya están descargados?
- ¿El **Reviewer** y el **PR Writer** necesitan `make`? Sin él, la vía de ejecución se cerraría casi por completo para esos **Roles**, porque el **Driver** ya corre el **Gate**.
- ¿La factory acepta issues escritos por terceros, o alguien con permisos los reescribe siempre como propios?
- ¿Qué permiso exige la factory en un cliente para contestar una pregunta: escritura, o ser de la organización?
- ¿Hay que fijar la versión del plugin `mattpocock-skills`, que hoy solo avisa?
