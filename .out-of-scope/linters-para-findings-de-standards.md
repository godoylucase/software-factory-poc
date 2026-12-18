# Linters para ahorrar rondas de corrección

No sumamos linters al **Gate** con el objetivo de bajar el costo en tokens de un **Run**.

## Por qué queda afuera

La idea era que los **Findings** mecánicos de Standards salieran de `make check`, para que el **Implementer** los arreglara en su propio **Attempt** sin abrir una ronda de corrección. Los datos no la respaldan. En los `review_findings` de los Runs #2, #5, #15 y #16 hay 14 **Findings**, 9 de Standards, y ninguna de las 4 rondas de corrección se habría evitado:

- **#2 (3 de Standards, 1 ronda)**: una condición redundante (`b.Repo != ""`), un comentario de ~110 caracteres y un doc comment mal reflowado. Un límite de largo solo detecta el segundo. La condición pasó el **Gate** con `staticcheck` y `unparam` activos, porque no es constante: solo da el mismo resultado con o sin ella. La ronda se abría igual.
- **#15 (1 de Standards, 1 de Spec, 1 ronda)**: «falla» en lugar de **Failure**. El README usa «falla» en decenas de líneas, como verbo y como sustantivo, así que un grep de los términos a evitar marcaría mucho texto ya aceptado. El **Finding** de Spec abría la ronda de todos modos.
- **#16 (5 de Standards, 4 de Spec, 2 rondas)**: documentación desactualizada y código duplicado entre piezas con tipos distintos. Son de criterio.

Una ronda se abre con un solo **Finding**: para ahorrarla, las herramientas tienen que atajar todos los de esa ronda, no algunos.

Además, `lll` mide todas las líneas, no solo los comentarios. Con límite 100 marca más de 1200 líneas de código de la factory, y con 120 alrededor de 500. Como `factory/.golangci.yml` viaja a los clientes, ese costo sería también de ellos.

## Qué la reabriría

**Run Summaries** nuevos con rondas en las que todos los **Findings** los detecte una herramienta. Un linter propuesto por otro motivo, como la prolijidad del código, es otra discusión.

## Pedidos anteriores

- #30: «Los Findings mecánicos de Standards abren una ronda de corrección»
