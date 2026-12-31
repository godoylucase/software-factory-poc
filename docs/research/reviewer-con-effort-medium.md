# El Reviewer con effort medium

## La pregunta

¿El **Reviewer** puede correr con effort `medium` en lugar de `high` sin encontrar menos problemas? Responde a [#33](https://github.com/godoylucase/software-factory-poc/issues/33).

## Fuentes y fecha

Reviews `medium` del 2026-12-27. Los de `high` son los publicados en cada PR y los que repitió [#69](https://github.com/godoylucase/software-factory-poc/issues/69) el 2026-12-24.

**Verificado:** los tres reviews terminaron con un **Report** válido, los **Briefs** son idénticos a los de #69 y coinciden Claude Code (2.1.347), el modelo (`claude-opus-5-5`) y el plugin `mattpocock-skills` (1.3.2). **Sin verificar:** el emparejamiento de los **Findings** lo hizo un solo modelo, que sabía cuál era cada config, sin una segunda lectura.

## Resultado

Las reglas se fijaron en #33 antes de la prueba. Preveían dos tandas de tres reviews; se corrió una.

| Regla | Pedía, en promedio de dos tandas | Primera tanda |
| --- | --- | --- |
| Costo de una tanda | 1164 mil o menos (`high`: 1455 mil) | **986 mil** (−32 %) |
| Problemas conocidos | 27 o más de 39 | **21** |
| De esos, los de Spec | 13 o más de 19 | **10** |

| **Run** | Costo en miles (`high` en #69 → `medium`) | `high` original | `high` repetido | `medium` |
| --- | --- | --- | --- | --- |
| #44 | 540 → 376 | 12 de 15 | 13 de 15 | 9 de 15 |
| #49 | 525 → 325 | 9 de 14 | 11 de 14 | 6 de 14 |
| #51 | 393 → 285 | 6 de 10 | 10 de 10 | 6 de 10 |

El costo está en tokens equivalentes a entrada nueva de Opus: escritura de cache 1,25×, lectura 0,1×, salida 5×.

**Por qué no hubo segunda tanda.** Para pasar tenía que encontrar 33 de 39, y el mejor review de `high` encontró 34. Con el nivel de la primera, la probabilidad es menor a 1 en 10 000, si cada problema se encuentra o se pierde por separado. Costaba otros 1000 mil. Lo decidió el HumanEngineer.

**La pérdida que más importa:** en #44, `medium` no vio que `parallel` daba éxito con datos incompletos cuando vencía el contexto. Los dos reviews de `high` lo encontraron.

`medium` trajo además 12 **Findings** que no estaban en la lista, diez de ellos de Standards. No se verificaron y, según las reglas, no compensan los perdidos.

## Conclusión

**El Reviewer sigue en `high`.** El ahorro es real, cerca de un 11 % del costo de un **Run**, pero `medium` encuentra menos que el peor review de `high`.

### Lo que esta prueba no dice

- **La lista favorece a `high`**, porque salió de sus reviews.
- **Son tres casos con un review cada uno.** Alcanza para ver que la pérdida es grande, no para medirla con precisión.
- **La versión no es la de hoy.** Se usó el código de `736bb4e`, anterior a que el **Reviewer** perdiera `make` ([#84](https://github.com/godoylucase/software-factory-poc/issues/84)). Se supone que la diferencia entre los dos efforts se mantiene.

## Los 39 problemas conocidos

Son los 27 **Findings** publicados y los 12 nuevos de #69. Dos **Findings** son el mismo si señalan el mismo defecto en el mismo código o comportamiento, aunque cambien la línea, el texto o el eje. «En parte» cuenta como encontrado: resolverlo dejaría sin hacer algo del original.

### #44 ([PR 48](https://github.com/godoylucase/software-factory-poc/pull/48))

| Problema | Eje | `high` original | `high` repetido | `medium` |
| --- | --- | --- | --- | --- |
| La goroutine del refresco no se controla ni se cierra | Standards | sí | no | no |
| `parallel` reimplementa `errgroup` | Standards | sí | no | no |
| `attemptPath` repite el comienzo de `attempt` | Standards | sí | sí | sí |
| Secuencia duplicada en `read` | Standards | sí | sí | sí |
| El helper `get` repite pedidos sin límite | Standards | sí | sí | sí |
| `parallel` da éxito con el contexto vencido | Spec | sí | sí | no |
| El POST de `dashboard.js` no pasa por el guard | Spec | sí | sí | sí |
| El transcript acepta cualquier worktree | Spec | sí | sí | sí |
| Ningún test falla si se lee el log entero | Spec | sí | sí | no |
| Ningún test falla si se relee el **Brief** o el **Report** | Spec | sí | sí | sí |
| Ningún test falla si `tokens.json` se lee dos veces | Spec | sí | sí | sí |
| No hay una goroutine por vista cada minuto | Spec | sí | sí | sí |
| `Asking` significa dos cosas | Standards | no | sí | no |
| El límite de 4 `gh` es por consulta y no global | Spec | no | sí | no |
| Los tests de falla hacen fallar todas las llamadas juntas | Spec | no | sí | sí |

### #49 ([PR 56](https://github.com/godoylucase/software-factory-poc/pull/56))

| Problema | Eje | `high` original | `high` repetido | `medium` |
| --- | --- | --- | --- | --- |
| `span` es un sinónimo a evitar | Standards | sí | sí | no |
| **Stage** en femenino | Standards | sí | sí | sí |
| Registro de tiempos y ticket duplicado en `gate.go` y `attempt.go` | Standards | sí | en parte | sí |
| Duplicación en el render del **Run Summary** | Standards | sí | en parte | en parte |
| `ticketOr` es un nombre confuso | Standards | sí | no | no |
| Ningún test verifica los segundos del **Gate** | Spec | sí | sí | sí |
| Ningún test verifica UTC | Spec | sí | no | no |
| `humanWait` agrega una regla y da un motivo falso | Spec | sí | sí | sí |
| El **Gate** del preflight no se registra y la documentación no lo dice | Spec | sí | no | no |
| Reloj inyectable en lugar de `synctest` | Standards | no | sí | no |
| El mismo `map[string]int` en cuatro lugares | Standards | no | sí | no |
| Un **Attempt** fallido pierde turnos y herramientas | Spec | no | sí | sí |
| Las herramientas cuentan a los subagentes y los turnos no | Spec | no | sí | no |
| Un **Resume** sobre un **Run Summary** viejo muestra Gates y Stages como completos | Spec | no | sí | no |

### #51 ([PR 58](https://github.com/godoylucase/software-factory-poc/pull/58))

| Problema | Eje | `high` original | `high` repetido | `medium` |
| --- | --- | --- | --- | --- |
| `finish` recibe un `true` sin nombre | Standards | sí | sí | sí |
| `writeFile` está mal ubicada y tiene un nombre genérico | Standards | sí | sí | en parte |
| La doc de `workspace` no contempla la caché | Standards | sí | en parte | sí |
| La clave de la caché está duplicada | Standards | sí | sí | sí |
| El test de borrar la caché no la prueba | Spec | sí | sí | sí |
| Falta el test de un **Run** sin datos | Spec | sí | en parte | no |
| «corrida» es un sinónimo a evitar | Standards | no | sí | no |
| `auditoria.md` no menciona `stats/` | Standards | no | sí | no |
| `pr` y `merged` se asignan dos veces | Standards | no | sí | sí |
| El test de `SINCE` no prueba que se use la caché | Spec | no | sí | no |

## El script

Es descartable y no forma parte de la factory. Se usa sobre una copia de `factory/` en `736bb4e`, con dos archivos agregados y el effort del **Reviewer** cambiado en `factory.json`. Cada caso va en un clon sin remoto y con la historia solo hasta el commit revisado, para que el **Reviewer** no pueda ver la corrección.

`factory/driver/noise.go` expone el **Brief** y la validación del **Report**:

```go
package driver

import (
	"context"
	"fmt"

	"github.com/godoylucase/software-factory-poc/factory/roles"
)

// ReviewBrief arma el Brief del primer Attempt del Reviewer de un Direct Run,
// como review y runAttempt. Solo para la medición descartable de #69.
func ReviewBrief(ctx context.Context, cfg Config, issue Issue, worktree, fixedPoint string) (brief string, schema []byte, mode string, err error) {
	def, err := roles.Get(string(RoleReviewer))
	if err != nil {
		return "", nil, "", err
	}
	size, err := diffSizeOf(ctx, worktree, fixedPoint)
	if err != nil {
		return "", nil, "", err
	}
	m := cfg.Review.modeFor(size)
	brief, err = renderBrief(def, briefData{
		Instructions: def.Prompt, FixedPoint: fixedPoint, BaseRef: cfg.baseRef(), Diff: size, ReviewMode: m,
		Attempt: 1, MaxAttempts: cfg.Attempts(StageReview), Ticket: issue, Parent: issue, Direct: true,
		ContextPointers: cfg.ContextPointers,
	})
	return brief, def.Schema, fmt.Sprintf("%s (%d líneas)", m, size.Lines), err
}

// CheckReview valida el Report con el schema entero y que el worktree quedó igual.
func CheckReview(ctx context.Context, worktree, start string, schema, report []byte) error {
	var rep reviewerReport
	if err := validateReport(schema, report, &rep); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	if rep.Status != "done" {
		return fmt.Errorf("status %s: %s", rep.Status, rep.BlockedReason)
	}
	status, err := gitOutput(ctx, worktree, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	head, err := gitOutput(ctx, worktree, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if status != "" || head != start {
		return fmt.Errorf("side_effect: HEAD %s, status %q", head, status)
	}
	return nil
}
```

`factory/cmd/noise/main.go` hace un review:

```go
// Medición descartable de #69: un review de un caso, con el Brief y el adapter de la factory.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/claudecli"
	"github.com/godoylucase/software-factory-poc/factory/driver"
)

func main() {
	config := flag.String("config", "", "factory.json")
	issueFile := flag.String("issue", "", "issue en JSON")
	repo := flag.String("repo", "", "clon aislado")
	fixed := flag.String("fixed", "", "punto fijo")
	head := flag.String("head", "", "commit revisado")
	out := flag.String("out", "", "carpeta del resultado")
	exe := flag.String("claude", "claude", "ejecutable")
	flag.Parse()
	ctx := context.Background()
	must := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}
	cfg, err := driver.LoadConfig(*config)
	must(err)
	raw, err := os.ReadFile(*issueFile)
	must(err)
	var issue driver.Issue
	must(json.Unmarshal(raw, &issue))
	brief, schema, mode, err := driver.ReviewBrief(ctx, cfg, issue, *repo, *fixed)
	must(err)
	must(os.MkdirAll(*out, 0o750))
	must(os.WriteFile(filepath.Join(*out, "brief.md"), []byte(brief), 0o600))
	tr, err := os.Create(filepath.Join(*out, "events.jsonl"))
	must(err)
	set := cfg.Role(driver.RoleReviewer, driver.DefaultRuntime)
	fmt.Printf("#%d modo %s, %s %s, timeout %s\n", issue.Number, mode, set.Model, set.Effort, set.Timeout)
	c, cancel := context.WithTimeout(ctx, set.Timeout)
	defer cancel()
	started := time.Now()
	res, invErr := claudecli.New(driver.RuntimeConfig{Executable: *exe}).Invoke(c, driver.Invocation{
		Role: driver.RoleReviewer, Edits: driver.RoleReviewer.Edits(), Ticket: issue.Number, Brief: brief, Schema: schema,
		Model: set.Model, Effort: set.Effort, Timeout: set.Timeout, Worktree: *repo, Transcript: tr,
	})
	secs := int(time.Since(started).Seconds())
	_ = tr.Close()
	_ = os.WriteFile(filepath.Join(*out, "report.json"), res.Report, 0o600)
	meta := map[string]any{"issue": issue.Number, "mode": mode, "seconds": secs, "turns": res.Turns, "tools": res.Tools, "tokens": res.Tokens}
	failed := invErr
	if failed == nil {
		failed = driver.CheckReview(ctx, *repo, *head, schema, res.Report)
	}
	if failed != nil {
		meta["error"] = failed.Error()
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(*out, "meta.json"), b, 0o600))
	fmt.Println(string(b))
	if failed != nil {
		os.Exit(1)
	}
}
```

`prepare.sh` arma los clones:

```bash
#!/bin/bash
# Arma los clones aislados. No invoca ningún modelo.
set -euo pipefail
S=$(cd "$(dirname "$0")" && pwd); SRC=$1; BIN=$2
while read -r n head fixed; do
  R=$S/cases/$n/repo; rm -rf "$S/cases/$n"; mkdir -p "$R"
  H=$(git -C "$SRC" rev-parse "$head^{commit}"); F=$(git -C "$SRC" rev-parse "$fixed^{commit}")
  git -C "$R" init -q -b "factory/issue-$n"
  git -C "$R" fetch -q --no-tags "$SRC" "$H"
  git -C "$R" reset -q --hard "$H"
  git -C "$R" update-ref refs/remotes/origin/main "$F"
  rm -f "$R/.git/FETCH_HEAD" "$R/.git/ORIG_HEAD"
  mkdir -p "$R/bin"; cp -R "$BIN/." "$R/bin/"
  echo "$H $F" > "$S/cases/$n/commits"
done <<C
51 28e5708 51be5ae
49 4b87a6f 78210c5
44 e1670ea 7902027
28 585b734 706298a
C
```

`review.sh` corre un caso en un entorno limpio:

```bash
#!/bin/bash
# review.sh <issue> <carpeta de salida> [claude]: UN review, sin reintentos.
set -euo pipefail
S=$(cd "$(dirname "$0")" && pwd); n=$1; out=$2; exe=${3:-claude}
read -r H F < "$S/cases/$n/commits"
mkdir -p "$S/nogh"
# Entorno limpio: nada de la sesión que lo lanza, y gh sin credenciales.
exec env -i HOME="$HOME" USER="$USER" PATH="$PATH" TERM=xterm TMPDIR="$(getconf DARWIN_USER_TEMP_DIR)" LANG=en_US.UTF-8 SHELL=/bin/zsh \
  GH_CONFIG_DIR="$S/nogh" GH_TOKEN=invalido \
  "$S/noise" -config "$S/src/factory.json" -issue "$S/issues/$n.json" -repo "$S/cases/$n/repo" \
  -fixed "$F" -head "$H" -out "$out" -claude "$exe"
```

`run-batch.sh` corre una tanda:

```bash
#!/bin/bash
# run-batch.sh <carpeta> [claude]: un review por caso, en serie y sin reintentos.
# En serie, como #69: el costo es una de las reglas y la caché de prompts depende del orden.
set -euo pipefail
S=$(cd "$(dirname "$0")" && pwd); OUT=$1; exe=${2:-claude}
[ -e "$OUT" ] && { echo "ya existe $OUT: no se repite nada"; exit 1; }
total=0
for n in 51 49 44; do
  if [ "$total" -ge 1500 ]; then echo "TOPE: $total mil, no se lanza #$n"; exit 2; fi
  "$S/review.sh" "$n" "$OUT/$n" "$exe" || { echo "FALLÓ #$n: no se repite ni se sigue"; exit 1; }
  k=$(python3 -I -c 'import json,sys;t=json.load(open(sys.argv[1]))["tokens"];print(round((t["uncached_input"]+1.25*t["cache_write"]+.1*t["cache_read"]+5*t["output"])/1000))' "$OUT/$n/meta.json")
  total=$((total + k)); echo "#$n: $k mil; acumulado $total mil"
done
```
