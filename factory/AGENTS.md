## Qué es este directorio

`factory/` es la software factory: el **Driver** que lleva un issue `ready-for-agent` a un PR y los prompts de sus **Roles**. Funciona sola: no lee ni importa nada de afuera de este directorio, y el repo que la aloja es un cliente que la usa ([ADR «Frontera de la factory»](docs/adr/0002-factory-boundary.md)). Un cambio acá no puede depender de un archivo del cliente, ni siquiera en un test.

Para entender cómo funciona, leé [`README.md`](README.md): es la entrada, con un índice de la Referencia. El detalle está por tema en [`docs/referencia/`](docs/referencia/), un archivo por tema: leé el del tema que toca el cambio, no todos. El vocabulario está en [`GLOSSARY.md`](GLOSSARY.md) y las decisiones en [`docs/adr/`](docs/adr/).

## Convenciones

- **Idioma**: los identificadores de código, tipos, paquetes e interfaces van en **inglés** (`Driver`, `Brief`, `Report`, `Stage`, etc.). La documentación (`README.md`, `docs/referencia/`, `GLOSSARY.md`, `docs/adr/`), los prompts de `roles/` y los mensajes que el **Driver** le muestra al HumanEngineer van en **español**.
- **Vocabulario**: los términos de `GLOSSARY.md`, sin los sinónimos que marca como «Evitar».
- **Lo propio de un cliente no entra**: los prompts de `roles/`, los tests y el código no nombran archivos, issues ni herramientas de un proyecto cliente. Lo que un cliente tiene que tener está en el «Contrato del cliente», en [`docs/referencia/contrato-del-cliente.md`](docs/referencia/contrato-del-cliente.md), y se actualiza en el mismo cambio que lo vuelve necesario.

## Estándares de código

La guía de estilo (Uber Go Style Guide como base, Go Code Review Comments como complemento) y sus excepciones están en [`CODING_STANDARDS.md`](CODING_STANDARDS.md). Quien implementa lo lee antes de escribir código; quien revisa lo usa como referencia de Standards.

## Comandos de calidad

El `Makefile` de este directorio es el contrato de verificación de la factory: humanos, agentes y CI corren los mismos targets, y cada target documenta su propósito con un comentario `##`. Las herramientas se instalan en la versión fijada, así que siempre van por `make`. Se corren desde `factory/`.

- **Al escribir código**: `make fmt` y después `make check`, que es el gate.
- **Después de un merge**: `make check` y `make test-integration`.
- **Al tocar `.golangci.yml`**: `make lint`, para ver que la config sigue cargando.

Si la factory vive dentro del repo de un cliente, el `Makefile` de ese repo puede delegar en estos targets; aun así, lo que vale para la factory es que pase su propio `make check`.
