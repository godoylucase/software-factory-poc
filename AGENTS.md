## Qué es este proyecto

La software factory: un **Driver** en Go que lleva un issue `ready-for-agent` a un PR listo para review, invocando a sus **Atomic Agents** con `claude -p`. Este repo es su origen y también su primer cliente: la factory se construye a sí misma corriendo `make factory ISSUE=<n>` sobre sus propios issues ([ADR «La factory vive en su propio repo»](factory/docs/adr/0005-own-repo-and-self-hosting.md)).

## Qué viaja a los clientes y qué no

Un cliente recibe la factory con `make deploy TO=<ruta absoluta del cliente>`, que copia **solo `factory/`**: los archivos que git no ignora. De ahí sale una regla para decidir dónde va cada archivo:

- **`factory/`**: el producto. Código, prompts de los **Roles**, templates, `GLOSSARY.md`, ADRs, `README.md` y su propio `AGENTS.md`. Todo lo que hay acá llega a cada cliente, así que no nombra nada propio de este repo ni de ningún cliente.
- **La raíz**: este repo como cliente de la factory y su trabajo interno. Este `AGENTS.md`, `factory.json`, el `Makefile` que delega en `factory/`, el CI, `docs/agents/`, las investigaciones de `docs/research/`, las skills de `.claude/` y el sitio de documentación de `website/`. Está versionado y nunca se distribuye.

Si algo tiene que vivir dentro de `factory/` y aun así no distribuirse, todavía no hay mecanismo: proponé un `factory/.factory-ignore` que respete `deploy` en lugar de esconderlo en otro lado.

## Antes de tocar `factory/`

Leé [`factory/AGENTS.md`](factory/AGENTS.md): tiene las convenciones del producto, y vale para todo cambio bajo `factory/`. La guía de estilo es [`factory/CODING_STANDARDS.md`](factory/CODING_STANDARDS.md); quien implementa la lee antes de escribir código y quien revisa la usa como referencia de Standards.

## Convenciones

- **Idioma**: identificadores de código, tipos, paquetes e interfaces en **inglés**. Documentación (`README.md`, glosario, ADRs, specs, issues, `website/`), prompts de los **Roles** y la conversación con el usuario en **español**.
- **Vocabulario**: los términos de [`factory/GLOSSARY.md`](factory/GLOSSARY.md), sin los sinónimos que marca como «Evitar».
- **Glosario y ADRs**: viven en `factory/` y no en la raíz, porque viajan con la factory. Un término nuevo va a `factory/GLOSSARY.md` y un ADR nuevo a `factory/docs/adr/`.
- **Autonomía**: en una sesión interactiva, [`AUTONOMY.md`](AUTONOMY.md) también dice qué decidir y qué preguntar. La pregunta va por chat y lo decidido se cuenta en el PR. Lanzar un **Run**, mergear y las conversaciones para tomar decisiones siguen sus propias reglas.
- **Research**: una investigación abierta va a `docs/research/`, con el formato de su [`README.md`](docs/research/README.md). Si termina en una decisión, la decisión va a un ADR o a `.out-of-scope/`.

## Comandos de calidad

El `Makefile` de la raíz delega cada target en `factory/Makefile`, el contrato de verificación (humanos, agentes, CI y la factory corren los mismos targets). `make help` los lista. Las herramientas se instalan en la versión fijada, así que siempre van por `make`.

- **Al escribir código**: `make fmt` y después `make check`, que es el gate.
- **Después de un merge**: `make check` y `make test-integration`.
- **Al tocar `factory/.golangci.yml`**: `make lint`, para ver que la config sigue cargando.
- **Al tocar `factory.mk`, `deploy`, `factory-init` o cualquier cosa que un cliente reciba**: `make test-factory-standalone`, que copia `factory/` fuera del repo como la recibe un cliente y corre su `make check` (corre en CI, fuera de `check` por lento).
- **Al tocar `website/`**: `npm run build` desde `website/`.
- **PRs**: título en formato Conventional Commits (`feat: …`, `fix: …`, con `(factory)` o `(website)` como scope cuando corresponda). Lo valida CI.
- **CI es convención, no bloqueo**: la protección de `main` exige un PR con una aprobación, pero no los checks. Mergeá solo con CI en verde. La única excepción la pide el HumanEngineer con `/merge-pr <pr> --force`, que reemplaza el CI por la verificación local.

## Software factory

`make factory ISSUE=<n>` lleva un issue `ready-for-agent` a un PR, y cuándo correrlo lo decide el HumanEngineer: si lo pide en el chat, corrélo en segundo plano, seguilo y reportá el PR o la causa del freno, como dice [`.claude/skills/factory/SKILL.md`](.claude/skills/factory/SKILL.md). Antes de lanzar, seguir o mergear un **Run**, leé [`docs/agents/software-factory.md`](docs/agents/software-factory.md).

El **Driver** corre desde el `factory/` del checkout donde se lanza `make factory`, no desde la rama del **Run**: un PR que cambia la factory no cambia al **Driver** que lo está construyendo. Lanzalo desde un checkout de `main` al día.

- **Breakdown**: `/to-tickets` sigue la [regla de `/to-tickets` de la factory](factory/docs/to-tickets.md), que manda sobre el paso de publicación del skill.

## Agent skills

### Issue tracker

Los issues y specs se gestionan en GitHub Issues (`gh` CLI) sobre `godoylucase/software-factory-poc`. Ver `docs/agents/issue-tracker.md`.

### Triage labels

Usa las cinco etiquetas de triage por defecto (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). Ver `docs/agents/triage-labels.md`.

### Domain docs

Un solo contexto, con el glosario y los ADRs dentro de `factory/`. Ver `docs/agents/domain.md`.
