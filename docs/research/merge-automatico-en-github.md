# Merge automático en GitHub según el riesgo

## La pregunta

¿Qué mecanismos de GitHub sirven para mergear sin intervención solo los PRs de riesgo bajo, y con qué límites? Sale del [issue #66](https://github.com/godoylucase/software-factory-poc/issues/66). El contexto: el **Driver** abre los PRs con el usuario del HumanEngineer, y cada repo cliente declararía en su config qué PRs se mergean solos.

## Respuesta corta

- **GitHub no sabe de riesgo.** Sabe de checks, aprobaciones, archivos y de quién mergea. Quién decide que un PR es de riesgo bajo es siempre código nuestro.
- **Con la identidad actual, las reglas por ruta no separan nada.** El HumanEngineer es a la vez autor y code owner, y según dos pruebas de terceros GitHub da por cumplida la regla de code owners en ese caso.
- **En un repo privado de plan gratuito no hay rulesets, ni auto-merge, ni code owners.** Lo único que sirve en todos los clientes es que decida y mergee el **Driver**.
- **Recomendación:** que el **Driver** decida y mergee, y que GitHub sea la red de seguridad donde el plan lo permita. El detalle está en la [conclusión](#conclusión).

## Fuentes y fecha

Consultadas el 2026-12-24.

- **docs.github.com**, el texto completo de cada página enlazada abajo. El plan que pide cada función sale de los avisos del repo [`github/docs`](https://github.com/github/docs/tree/4810584fb4e8cbac9a162cda0bdcad0b35de0dea/data/reusables/gated-features) (commit `4810584`).
- **Changelog de GitHub**, para [las aprobaciones de Actions](https://github.blog/changelog/2022-01-14-github-actions-prevent-github-actions-from-approving-pull-requests/) (2022).
- **Código de `gh`** v2.107.0, [`merge.go`](https://github.com/cli/cli/blob/v2.107.0/pkg/cmd/pr/merge/merge.go).
- **Este repo**, leído con `gh api`: el [ruleset de `main`](https://github.com/godoylucase/software-factory-poc/rules/30453080), los ajustes de Actions y los checks del PR #62.
- **Pruebas publicadas por terceros** en discusiones e issues de GitHub. Van marcadas como tales: no son documentación.

No se cambió ningún ajuste ni se probó nada en un repo propio.

## Qué hay en cada plan

| Función | Público, cuenta personal gratuita | Privado, plan gratuito | Privado, GitHub Pro |
| --- | --- | --- | --- |
| [Rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets) y [protección de rama](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches) | Sí | No | Sí |
| [Auto-merge](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/automatically-merging-a-pull-request) | Sí (acá está desactivado) | No | Sí |
| [Code owners](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners) | Sí | No | Sí |
| [Reviewers obligatorios por archivo](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets#required-reviewers) | No: pide equipos, que solo existen en organizaciones | No | No |
| [Merge queue](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue) | No: solo repos de organizaciones | No | No |
| [Actions](https://docs.github.com/en/billing/concepts/product-billing/github-actions) | Gratis en runners estándar | USD 12 de cómputo por mes | USD 18 de cómputo por mes |

En el repo privado gratuito quedan los PRs, los checks de Actions a título informativo y el merge por API. Nada impide mergear en rojo: el control lo pone quien mergea.

## Qué hace cada mecanismo

### Auto-merge

Mergea cuando se cumplen las reviews y los checks **obligatorios**, y [lo activa cualquiera con permiso de escritura](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/automatically-merging-a-pull-request), PR por PR. Eso permite activarlo solo en los de riesgo bajo. Tiene dos trampas:

- **Sin checks obligatorios no espera al CI.** `gh pr merge --auto` mergea en el momento si el PR ya se puede mergear, y [cuenta como tal el estado `UNSTABLE`](https://github.com/cli/cli/blob/v2.107.0/pkg/cmd/pr/merge/merge.go#L826), que es el de un PR con checks no obligatorios sin pasar.
- **No usa el bypass.** Un actor con bypass mergea sin aprobación si llama a la API, pero su auto-merge queda esperando la aprobación. Lo muestra [una prueba pública de un tercero](https://github.com/orgs/community/discussions/208718), que cuenta que el soporte de GitHub lo confirmó como esperado. GitHub [no lo documenta](https://github.com/github/docs/issues/45265). En esa discusión, dos personas dicen que con el modo de bypass `exempt` sí funciona.

### Checks obligatorios

| Qué pasa con el check | Resultado |
| --- | --- |
| El workflow entero no corre (filtro `paths`, de rama o mensaje del commit) | Queda pendiente y [bloquea el merge](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks#handling-skipped-but-required-checks) |
| Un job se saltea por su `if` | [Cuenta como éxito](https://docs.github.com/en/pull-requests/reference/status-checks) |
| Un job se saltea porque falló otro del que depende (`needs`) | [Puede no bloquear](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks#handling-skipped-but-required-checks); se evita con `always()` |
| Pasó en un commit anterior | No vale: tiene que pasar en el último |
| Lo generó un workflow disparado por `workflow_dispatch` | No cuenta |

En este repo se pueden exigir los cinco checks de `ci.yml` (`make check`, `make test-factory-standalone`, `make test-race (oldstable)`, `make test-race (stable)` y `make test-integration`) y `Título semántico`, porque corren en cada PR. `npm run build`, de `docs.yml`, no: tiene filtro `paths` y dejaría bloqueado todo PR que no toque `website/`.

Dos límites sobre cuánto se puede confiar en un check:

- Cualquiera con escritura [puede fijar el estado de un check](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets#require-status-checks-to-pass-before-merging), salvo que la regla exija una GitHub App como origen.
- `pull_request` corre el workflow [desde el commit de merge del PR](https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target): un PR que edita `.github/workflows/` edita el check que lo evalúa. `pull_request_target` usa la rama por defecto, pero GitHub ahora lo bloquea por defecto en repos públicos.

### Reglas por ruta

`CODEOWNERS` es lo único por ruta que hay en una cuenta personal. El archivo se lee [de la rama base](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners#codeowners-and-forks), así que un PR no puede bajar su propia exigencia, y una ruta sin dueño queda fuera de la regla. En teoría alcanza para separar «rutas con dueño, necesitan OK» de «rutas libres».

En la práctica depende de quién abre el PR:

- **Autor = code owner (hoy):** no frena. En [una prueba de noviembre de 2026](https://github.com/shundeev/dev-kit/issues/22#issuecomment-6800440287), GitHub dio la regla por cumplida cuando el autor era dueño de todo lo que cambiaba. Otra persona vio [lo mismo en 2024](https://github.com/orgs/community/discussions/14866#discussioncomment-10453891), con cero aprobaciones exigidas. La documentación no lo dice, y otros usuarios de esa discusión cuentan que quedan bloqueados.
- **Autor = otra identidad:** la regla sirve, porque el dueño puede aprobar.

Aun así, la ruta es una señal parcial: no distingue un cambio de comportamiento de un arreglo de texto en el mismo archivo. Los push rulesets restringen rutas, pero [solo en repos privados o internos de plan Team](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets#push-rulesets), y bloquean el push, no el merge.

### Aprobación y bypass

- [El autor no puede aprobar su propio PR](https://docs.github.com/en/pull-requests/how-tos/review-pull-requests/approving-a-pull-request-with-required-reviews). Por eso `/merge-pr` usa `--admin`.
- El bypass [se da por ruleset](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository#granting-bypass-permissions-for-your-branch-or-tag-ruleset), y [los rulesets sobre una misma rama se suman](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets#about-rule-layering). De ahí se infiere algo útil: con la aprobación en un ruleset (bypass para admin) y los checks en otro (sin bypass), `--admin` saltearía la aprobación pero no el CI. El costo es que `/merge-pr --force` dejaría de poder mergear sin CI.
- El modo `exempt` [no evalúa las reglas y no deja registro del bypass](https://docs.github.com/en/rest/repos/rules#create-a-repository-ruleset).
- Ninguna regla protege de quien administra el repo: el token que hoy usa el **Driver** puede cambiar el ruleset. Con esa identidad, las reglas atajan errores del **Driver**, no un uso indebido del token.

## Con qué identidad salen los PRs

| Identidad | Qué cambia | Límites |
| --- | --- | --- |
| **El usuario del HumanEngineer** (hoy) | Nada que instalar | No puede aprobar sus PRs, y los code owners no separan riesgo |
| **GitHub App** | [La actividad se atribuye a la App](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/authenticating-as-a-github-app-installation): el HumanEngineer aprueba con una review normal. Sus PRs [disparan el CI sin pasos extra](https://docs.github.com/en/actions/concepts/security/github_token). Sin el permiso «Workflows» [no puede editar `.github/workflows/`](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app) | Una App por cliente, o una compartida, y una clave privada [que no vence](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/managing-private-keys-for-github-apps) en la máquina que corre el **Run**: la alternativa sin clave pide una App de una organización. El token dura una hora, así que puede vencer en medio de un **Run**. No puede ser code owner, que es siempre un usuario o un equipo |
| **Cuenta aparte** | Igual que la App, como colaborador con escritura. Los términos permiten [una cuenta de máquina gratuita](https://docs.github.com/en/site-policy/github-terms/github-terms-of-service#3-account-requirements) además de la personal | Necesita un token clásico, porque los fine-grained [no sirven para colaboradores](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens#fine-grained-personal-access-tokens-limitations) |
| **`GITHUB_TOKEN`** | Nada: no sirve para abrir los PRs, porque [solo existe dentro de un job de Actions](https://docs.github.com/en/actions/concepts/security/github_token) y el **Driver** corre en una máquina | El CI de un PR abierto así espera que alguien lo apruebe a mano |

### Un bot que aprueba

La otra vía es dejar los PRs como están y que otra identidad apruebe los de riesgo bajo:

- **`GITHUB_TOKEN`:** puede aprobar si se activa [un ajuste del repo](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository#preventing-github-actions-from-creating-or-approving-pull-requests), apagado por defecto y también acá. GitHub agregó ese control porque [esas aprobaciones cumplen el requisito](https://github.blog/changelog/2022-01-14-github-actions-prevent-github-actions-from-approving-pull-requests/), y [advierte del riesgo](https://docs.github.com/en/actions/reference/security/secure-use#preventing-github-actions-from-creating-or-approving-pull-requests). Con el ajuste activo, un PR que edite un workflow puede aprobarse solo.
- **Una GitHub App:** la documentación pide que apruebe alguien con escritura. Según [una prueba de un tercero](https://github.com/mayusuk/agent-loop/issues/343), con `contents: read` la aprobación no cuenta; quienes lo hicieron andar le dieron escritura. [Otro reporte abierto](https://github.com/Access-Time/access-guild/issues/45) cuenta que la segunda aprobación, después de un push, no sumó.

Lo que hace `GITHUB_TOKEN` [no dispara otros workflows](https://docs.github.com/en/actions/concepts/security/github_token), con pocas excepciones. Si fuera quien mergea, el push a `main` no correría `ci.yml` ni publicaría el sitio con `docs.yml` (inferido de esa regla).

## Qué se verificó y qué no

**Verificado en documentación, código o la API:** los planes, los checks salteados, que el autor no se aprueba, los actores y modos de bypass, los eventos de `GITHUB_TOKEN`, los límites de los tokens, qué hace `gh pr merge --auto`, y la configuración y los nombres de los checks de este repo.

**Solo en pruebas de terceros:**

- La regla de code owners se da por cumplida si el autor es el dueño. Hay relatos en contra.
- Auto-merge no usa el bypass, salvo en modo `exempt`.
- La aprobación de una App cuenta solo si tiene `contents: write`.

**Inferido, sin probar:**

- Con dos rulesets, `--admin` saltea la aprobación y no los checks.
- Un merge hecho con `GITHUB_TOKEN` no dispara los workflows de `main`.
- En un repo privado gratuito, el merge por API funciona sin `--admin`, porque no hay reglas que saltear.

Todo lo de estas dos listas se puede probar en un repo público descartable, salvo el último punto, que pide uno privado.

## Conclusión

### Opciones

| | A. Mergea el **Driver** | B. Auto-merge de GitHub | C. App autora más auto-merge | D. Bot que aprueba más auto-merge |
| --- | --- | --- | --- | --- |
| **Cómo separa el riesgo** | El **Driver** aplica la config del cliente al diff | El **Driver** activa auto-merge solo en los de riesgo bajo | Igual que B, y además code owners por ruta | El bot aprueba solo los de riesgo bajo |
| **Quién hace esperar al CI** | El **Driver**; en repos con rulesets, también GitHub | GitHub, con checks obligatorios | GitHub | GitHub |
| **Privado gratuito** | Sí | No | No | No |
| **Cambios en GitHub** | Ninguno; conviene separar el ruleset en dos | Exigir checks, activar auto-merge y sacar la aprobación obligatoria (o eximir de ella al admin con `exempt`) | Los de B, más una App y su clave | Exigir checks, activar auto-merge y dar escritura a una segunda identidad |
| **PRs de riesgo alto** | Como hoy, con `/merge-pr` | Sin aprobación obligatoria, nada los frena en GitHub, salvo un check de riesgo | El HumanEngineer aprueba de verdad | Como hoy |
| **Costo principal** | El **Driver** pasa a esperar el CI y su trabajo ya no termina en el PR | Hay que aflojar el ruleset | Instalar y cuidar una App por cliente | La aprobación deja de significar que miró una persona |

### Recomendación

**Empezar por A, con GitHub como red donde se pueda, y dejar C para cuando haga falta una aprobación humana real.** Es la única que funciona igual en todos los clientes, no pide otra identidad y deja la regla de riesgo en código determinista y versionado, que es donde el [ADR 0001](../../factory/docs/adr/0001-deterministic-driver-and-atomic-agents.md) pone las decisiones del flujo. En concreto:

1. El **Driver** lee la política **desde la rama base**, para que un PR no pueda relajar la suya. Sin política declarada, no mergea nada: es el comportamiento de hoy.
2. Decide con señales que calcula él: rutas y tamaño del diff, y los trailers `Behavior-Change:`. Un cambio en workflows, en `factory.json` o en la propia política nunca es de riesgo bajo.
3. Espera, en el último commit, los checks que nombra la política y mergea ese SHA con `--match-head-commit`. Si uno falta, no corre o se saltea, no mergea: es más estricto que GitHub, que da por bueno un job salteado.
4. En repos con rulesets, usa el bypass solo para la aprobación, y los checks van en un segundo ruleset sin bypass, para que un error del **Driver** no pueda mergear en rojo.

B sola no conviene: no cubre los privados gratuitos y, con la identidad actual, obliga a sacar la aprobación. D agrega una identidad con escritura sin sumar una revisión.

La decisión es del HumanEngineer. Si elige A, B o C, hace falta un ADR: hoy el [contrato del cliente](../../factory/docs/referencia/contrato-del-cliente.md) dice que el **Driver** termina antes del merge.

### Preguntas abiertas

- ¿El merge es un **Stage** nuevo del **Run** o un comando aparte? Un **Run** que espera al CI dura más y suma un caso al **Resume**.
- ¿Qué hace el **Driver** si el cliente no tiene CI: alcanza el **Gate** final o no mergea nunca?
- ¿El Merge Danger puede influir? Lo redacta un modelo, así que como mucho debería servir para frenar un merge, no para habilitarlo.
- ¿Quién verifica `main` después de un merge automático y quién revierte? Hoy lo hace `/merge-pr`.
- ¿Se mantiene `/merge-pr --force` si los checks pasan a ser obligatorios sin bypass?
- ¿`factory-doctor` debería avisar si la política pide merge automático y el repo no exige checks?
