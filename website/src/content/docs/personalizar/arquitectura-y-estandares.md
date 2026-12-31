---
title: Arquitectura y estándares
description: Cómo lograr que las implementaciones y los reviews sigan los patrones de tu repo.
---

Un agente no deduce tus reglas leyendo el código. Si en tu repo el dominio no importa la infraestructura, o los errores se envuelven de una forma concreta, eso tiene que estar escrito en algún lado, o verificado por una herramienta. Esta página cubre las dos cosas.

## Cómo llegan tus reglas a los agentes

Los tres agentes arrancan leyendo los mismos archivos, que el `Brief` les nombra en el orden de `context_pointers`:

| Archivo | Qué le toca |
| --- | --- |
| `AGENTS.md` | Siempre primero. Qué es el proyecto, convenciones, estructura y comandos de calidad. |
| `CODING_STANDARDS.md` | La guía de estilo y las excepciones. El `Implementer` escribe el código con él, y el `Reviewer` lo usa como referencia del eje de estándares. |
| `GLOSSARY.md` | El vocabulario del dominio, para que los nombres del código y de los tests coincidan con los tuyos. |

Los valores por defecto son esos tres. Aparte, el `Brief` del `Implementer` y el del `Reviewer` nombran siempre `AUTONOMY.md`, aunque no esté en `context_pointers`: es tu política de autonomía, y se cuenta en [Cuándo preguntar](#cuándo-preguntar).

Podés sumar los que quieras en `factory.json`, siempre con `AGENTS.md` primero:

```json
{
  "context_pointers": [
    "AGENTS.md",
    "CODING_STANDARDS.md",
    "GLOSSARY.md",
    "ARCHITECTURE.md",
    "docs/adr/README.md"
  ]
}
```

:::caution
Cada context pointer es un archivo, no una carpeta. `factory-doctor` falla con «falta `docs/adr`» si apuntás a un directorio. Para que los agentes conozcan tus decisiones de arquitectura, armá un archivo índice que las resuma en una línea cada una y enlace a cada ADR.
:::

Además, el `Reviewer` usa el skill `code-review`, que por su cuenta busca en el repo todo archivo que documente cómo escribir código, como un `CONTRIBUTING.md`. `CODING_STANDARDS.md` siempre entra en esa lista.

## Qué va en cada archivo

`factory-init` crea los tres, y también `AUTONOMY.md`. En `AGENTS.md` y `CODING_STANDARDS.md`, cada sección trae una marca `TODO(factory):` que completás vos; el glosario arranca vacío, y eso es válido. `AUTONOMY.md` viene listo para usar. Esto es lo que va en cada uno.

### AGENTS.md

Es lo primero que lee cada agente, y también lo que carga `claude` solo, porque `CLAUDE.md` lo importa. Poné lo que no se deduce del código:

- Qué hace el proyecto, en dos o tres oraciones.
- La estructura de directorios y qué vive en cada una: dónde van los casos de uso, los puertos, los adaptadores.
- El idioma de los identificadores y de la documentación.
- Los **comandos de calidad**, como targets de `make`. El `Implementer` corre `make factory-gate` y además lo que esta sección le pida.

El template ya trae una sección «Autonomía» que manda a `AUTONOMY.md`.

### CODING_STANDARDS.md

Tres secciones, cada una con una función:

- **Guía base**: la guía de estilo publicada que seguís y qué manda si dos reglas chocan.
- **Excepciones**: las reglas propias del proyecto, cada una con su motivo.
- **Lo que hace cumplir la herramienta**: qué comprueban el formato, el lint y los tests. Es lo que le dice al `Reviewer` que no lo revise a mano.

Qué decide solo el `Implementer` y qué te pregunta no va acá: va en `AUTONOMY.md`.

### AUTONOMY.md

Tu política de autonomía. Vive siempre en la raíz y viene con un texto listo para usar: lo ajustás si querés otro límite. Qué va adentro está en [Cuándo preguntar](#cuándo-preguntar).

### GLOSSARY.md

Un glosario sin términos es válido. Si tu dominio tiene palabras con un sentido preciso (un «pedido» no es una «orden»), definilas acá y marcá los sinónimos que no querés ver. El skill de `tdd` lo lee para nombrar los tests.

## Reglas que un agente puede cumplir

Un agente cumple lo que puede comprobar, y el `Reviewer` solo puede señalar lo que puede comparar con algo escrito. Tres hábitos ayudan:

- **Una regla verificable.** «El paquete `domain` no importa `infra`» se puede comprobar. «Mantené el código desacoplado» no.
- **El motivo al lado.** Con el porqué, el agente decide bien los casos que la regla no previó.
- **Solo lo que querés hacer cumplir.** El `Reviewer` hace una sola ronda, no marca severidad y el `Implementer` corrige todos sus hallazgos. Cada regla aspiracional que escribas es un hallazgo en potencia que se va a corregir.

Antes y después:

```markdown
<!-- Difícil de cumplir y de revisar -->
- Seguí una arquitectura limpia y evitá el acoplamiento.

<!-- Se puede cumplir y se puede revisar -->
- `internal/domain` no importa nada de `internal/infra` ni de `net/http`.
  Motivo: el dominio se prueba sin red ni base de datos.
- Un caso de uso recibe sus dependencias como interfaces definidas en
  `internal/domain/ports`, y las implementa un adaptador de `internal/infra`.
- Los errores que cruzan una capa se envuelven con `fmt.Errorf("…: %w", err)`;
  nunca se compara el texto del error.
```

Aunque tu repo no documente nada, el eje de estándares aplica una lista fija de olores de código, como nombres que no dicen qué hacen o lógica duplicada. Son criterios de juicio y lo que documentes manda sobre ellos: si tu repo acepta algo que esa lista marcaría, escribilo en `CODING_STANDARDS.md`.

## Que lo haga cumplir una herramienta

Un estándar escrito guía al agente, pero no lo obliga: el modelo puede pasarlo por alto, y el `Reviewer` también. Lo que sí es determinista es el `Gate`. Por eso, para las reglas de arquitectura que podés expresar como código, conviene un check que las verifique, y que forme parte de `factory-gate`.

| Stack | Herramientas que verifican dependencias entre capas |
| --- | --- |
| Go | `depguard` (dentro de `golangci-lint`), `go-arch-lint` |
| TypeScript y JavaScript | `dependency-cruiser`, `eslint-plugin-boundaries` |
| Python | `import-linter` |
| Java y Kotlin | `ArchUnit` |
| .NET | `NetArchTest` |

Se conectan como cualquier otro check de [tu `Gate`](/personalizar/factory-gate/):

```make
## arch: las capas no se saltean dependencias
arch:
	@npx depcruise --config .dependency-cruiser.cjs src

## factory-gate: Gate de cada ticket de la software factory
factory-gate: fmt-check lint arch test
```

Cuando el agente rompe la regla, el `Gate` da rojo, el agente recibe el final del log con el archivo y la regla, y corrige en el intento siguiente. Para que eso funcione, el mensaje del check tiene que nombrar la regla y la ruta.

Si tu repo ya tiene violaciones, el `Gate` va a dar rojo sobre la base y el `Run` no va a arrancar. Primero llevalo a verde: permití explícitamente las violaciones que existen y exigí que no aparezcan nuevas. Después las vas cerrando.

Lo que hace cumplir la herramienta va también en la sección «Lo que hace cumplir la herramienta» de `CODING_STANDARDS.md`. Así el `Reviewer` no gasta su atención en eso, y el agente sabe por qué falló.

## Cuándo preguntar

`AUTONOMY.md`, en la raíz de tu repo, es tu política de autonomía: dice qué decide solo el `Implementer` durante un `Run` y qué te pregunta. `factory-init` lo crea con un texto listo para usar, en tres secciones:

- **Decidir y contarlo**: lo que el issue no fija, si hay una recomendación clara y cambiarlo después del merge es otro PR común, sin romper a nadie ni migrar datos.
- **Preguntar siempre**: cambiar el alcance, el contrato con quien usa el proyecto, seguridad, costos, una dependencia nueva, un punto de prueba nuevo, distinto de los que fijó el issue (ver [Escribir issues](/personalizar/escribir-issues/)), o algo irreversible.
- **Ante la duda**: preguntar, juntando todas las preguntas en una sola vez.

Ajustalo a tu repo. Ejemplos que conviene sumar a «Preguntar siempre»:

- Cambiar una interfaz pública o un esquema de base de datos.
- Crear un paquete o una capa que no existe.

Cada regla que sumás a «Preguntar siempre» es una pausa del `Run`. Dejá las que te importan de verdad. Dos reglas no se aflojan desde ahí: el `Implementer` nunca hace lo que tiene prohibido (commitear, pushear, usar `gh`) y, si dos comportamientos pedidos se contradicen, siempre pregunta. Si otro archivo de contexto también dice cuándo preguntar, gana la regla más estricta. Un `Run` no puede cambiar tu `AUTONOMY.md`: si el `Implementer` lo edita, ese `Attempt` falla.

### Cuando pregunta

El `Implementer` devuelve `open_question` en lugar de elegir. Recorre todo el ticket antes, así recibís todas las preguntas juntas, y cada una trae qué recomienda y por qué pregunta: por duda, porque tu política lo pide o porque el issue se contradice. El `Driver` pasa el issue a `needs-info`, deja las preguntas comentadas y frena. Contestás (un «sí» acepta la recomendación), volvés a poner `ready-for-agent` y retomás (ver [Qué hacer si un Run frena](/guias/run-frenado/)).

### Cuando decide solo

Lo que tu política le deja decidir, lo decide y lo cuenta: qué había que decidir, qué eligió, qué descartó y por qué. El `Driver` guarda cada decisión en sus commits y las copia, textuales, en la sección «Decisiones tomadas sin preguntar» del pull request, justo después del resumen. Dice «Ninguna» si no hubo, y separa las que el `Implementer` tomó al corregir el review, que no vio ningún `Reviewer`. Así las revisás sin leer el diff entero.

El `Reviewer` recibe tu política y esas decisiones. Marca como hallazgo una decisión que había que preguntar o una que no se contó, pero no una permitida y contada, aunque él hubiera elegido otra cosa.

### Si venís de una versión anterior

Antes, «Cuándo preguntar» era una sección de `CODING_STANDARDS.md`. Si tu repo la tiene, movela a `AUTONOMY.md`. Mientras tanto sigue valiendo, porque `CODING_STANDARDS.md` es un archivo de contexto, y si las dos dicen cosas distintas gana la más estricta.

## Mantenerlo al día

Los agentes leen estos archivos en la copia de trabajo del `Run`. Eso tiene dos consecuencias:

- Un cambio en tus estándares tiene que estar en la rama base antes de lanzar el `Run`. El preflight también comprueba que los archivos de contexto y `AUTONOMY.md` existan en la base, no solo en tu carpeta.
- Si cambiás los estándares mientras un `Run` está frenado, llevá la rama base a la rama del `Run` antes de retomarlo.

## Un ejemplo completo

Un servicio en capas, con las reglas repartidas entre lo escrito y lo verificado:

```markdown
## Estructura

- `internal/domain`: entidades y puertos (interfaces). Sin dependencias externas.
- `internal/app`: casos de uso. Dependen solo de `domain`.
- `internal/infra`: adaptadores (HTTP, base de datos). Implementan los puertos.

## Comandos de calidad

- Al escribir código: `make fmt` y después `make check`.
- Las reglas de capas las verifica `make arch`, que corre dentro de `make check`.
```

Con `arch` dentro de `factory-gate`, la regla de capas la hace cumplir la máquina. El texto de `AGENTS.md` le dice al agente dónde va cada cosa, para que acierte a la primera y no necesite el reintento.
