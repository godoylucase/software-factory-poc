---
title: Configuración
description: Los campos del archivo factory.json.
---

La configuración vive en `factory.json`, en la raíz de tu repo. `make factory-init` lo crea con estos valores, y lo único que tenés que completar es `github.repo`.

```json
{
  "github": {
    "executable": "gh",
    "repo": "tu-usuario/tu-repo",
    "base_branch": "main"
  },
  "context_pointers": ["AGENTS.md", "CODING_STANDARDS.md", "GLOSSARY.md"],
  "runtimes": {
    "claude": {
      "executable": "claude"
    }
  },
  "roles": {
    "implementer": {
      "claude": { "model": "claude-opus-5-5", "effort": "medium", "timeout": "60m" }
    },
    "reviewer": {
      "claude": { "model": "claude-opus-5-5", "effort": "high", "timeout": "45m" }
    },
    "pr_writer": {
      "claude": { "model": "claude-sonnet-5-5", "effort": "medium", "timeout": "15m" }
    }
  },
  "concurrency": {
    "implementers": 3
  },
  "review": {
    "single_agent_max_lines": 400
  },
  "attempts": {
    "implementation": 2,
    "integration": 2,
    "review": 2,
    "pr": 2
  },
  "gate": {
    "failure_log_lines": 80
  }
}
```

## Campos

| Campo | Qué define | Si falta |
| --- | --- | --- |
| `github.executable` | El comando de GitHub CLI. | Es obligatorio |
| `github.repo` | Tu repo, como `usuario/nombre`. | Es obligatorio |
| `github.base_branch` | La rama contra la que se abre el pull request. | `main` |
| `context_pointers` | Los archivos que todo agente lee antes de trabajar. El primero tiene que ser `AGENTS.md`. | `AGENTS.md`, `CODING_STANDARDS.md`, `GLOSSARY.md` |
| `runtimes.<runtime>.executable` | El comando de cada herramienta de agentes. Hoy solo `claude`. | Es obligatorio |
| `roles.<rol>.<runtime>` | `model`, `effort` y `timeout` de cada agente: `implementer`, `reviewer` y `pr_writer`. | Es obligatorio |
| `concurrency.implementers` | Cuántos tickets se resuelven a la vez. | `3` |
| `review.single_agent_max_lines` | Hasta cuántas líneas cambiadas revisa un solo agente; por encima, el review usa dos subagentes, uno por eje. `0` es siempre dos. | `400` |
| `attempts.<etapa>` | Cuántos intentos tiene cada etapa: `implementation`, `integration`, `review` y `pr`. | `2` |
| `gate.failure_log_lines` | Cuántas líneas del log recibe el agente cuando tus pruebas fallan. | Es obligatorio |

Qué pruebas se corren no se configura acá, sino en el target `factory-gate` de tu `Makefile` ([cómo definirlo](/personalizar/factory-gate/)).

Cada `context_pointers` es un archivo, no una carpeta, y `factory-doctor` falla si falta. Para saber cuándo tocar cada campo, mirá [Ajustar modelos, tiempos e intentos](/personalizar/ajustar-config/).
