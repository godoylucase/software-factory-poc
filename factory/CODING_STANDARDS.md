# Estándares de código

Este documento baja la guía de estilo de la factory a reglas que lee quien escribe código (humano o agente) y quien lo revisa. Es la misma guía que usa el repo que hoy la aloja, copiada acá para que la factory funcione sola ([ADR «Frontera de la factory»](docs/adr/0002-factory-boundary.md)).

## Guía base

1. **[Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md)** es la base.
2. **[Go Code Review Comments](https://go.dev/wiki/CodeReviewComments)** cubre lo que Uber no define.
3. Si dos reglas chocan, gana la de Uber.

No se copia el contenido de las guías: se aplican tal cual están publicadas, con las excepciones de abajo.

## Excepciones explícitas a Uber

- **Atomics:** usar `sync/atomic` de la stdlib, no `go.uber.org/atomic`, que quedó desactualizado.
- **Mocks:** fakes escritos a mano para los seams (GitHub y el runtime), no `go.uber.org/mock`.

Cualquier excepción nueva se anota en este documento y, si cambia una decisión, en un ADR de `docs/adr/`.

## Lo que ya hace cumplir la herramienta

No hace falta revisarlo a mano: `make check` falla si no se cumple.

- **Formato e imports:** gofumpt y gci (stdlib, terceros, módulo propio), con `make fmt`.
- **Lint:** el set de `.golangci.yml` (errcheck, staticcheck, revive, errorlint, gosec, sloglint, paralleltest, entre otros).
- **Excepciones al lint:** solo puntuales, con `//nolint:<linter> // motivo` en la línea. Nunca genéricas.

## Lo que sí se revisa a mano

La herramienta no detecta estas reglas, así que el review las verifica:

- **Idioma:** identificadores, tipos y paquetes en inglés; documentación, prompts y mensajes al HumanEngineer en español (ver `AGENTS.md`).
- **Vocabulario del dominio:** los términos de `GLOSSARY.md`, sin los sinónimos que el glosario marca como «Evitar».
- **Tests:** aserciones con testify `require` (o `assert` cuando conviene seguir tras un fallo) en los `_test.go`. La excepción son los fakes sin tests propios (`driver/fakegithub_test.go`, `driver/fakeruntime_test.go`): no definen tests ni aserciones.
- **Tiempo en tests:** los tests que dependen del tiempo usan `testing/synctest`, sin `time.Sleep` fuera de una burbuja `synctest`. Dentro de la burbuja, `time.Sleep` es válido porque avanza el reloj falso. El reloj real (`time.Sleep`, `time.Now`) solo se admite cuando un comentario junto al código explica por qué hace falta tiempo real, como un test que espera a un proceso del sistema operativo.
- **Contratos entre paquetes:** lo que un paquete lee de lo que escribe otro (nombres de archivos, mensajes del log, marcas) se nombra una sola vez, exportado por el paquete que lo escribe. Un texto copiado a mano en el paquete que lo lee deja pasar los tests cuando el que lo escribe lo cambia.
- **Frontera:** ni el código ni los tests leen un archivo de afuera de `factory/`. Un test que lo haga pasa dentro del repo del cliente y falla con la factory copiada sola.
