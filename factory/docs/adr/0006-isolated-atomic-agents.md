# Los Atomic Agents corren aislados de la configuración personal

Cada invocación de `claude -p` que hacía el **Driver** arrancaba con la configuración personal de quien lo lanzaba: los servidores MCP del usuario y de claude.ai, todos sus plugins y skills, sus hooks y su `CLAUDE.md` de usuario. Eso costaba tokens en cada **Attempt** y en cada subagente (≈13k por invocación, ~26 % del primer turno, medido en [#27](https://github.com/godoylucase/software-factory-poc/issues/27)), y hacía que el contexto de un **Atomic Agent** cambiara de una máquina a otra: un cliente corría la factory con la configuración del HumanEngineer de turno. Decidimos que el adapter `claude` aísle a cada **Atomic Agent** y le dé solo lo que definen la factory y el cliente.

## Decisión

1. **Cada invocación de `claude -p` lleva siempre tres flags de aislamiento:**
   - `--strict-mcp-config`: ningún servidor MCP salvo los que pasa el adapter.
   - `--setting-sources project`: solo los settings del proyecto, así que no cargan los plugins, los hooks ni el `CLAUDE.md` de usuario. El `CLAUDE.md` del repo cliente, que importa `AGENTS.md`, sí carga.
   - `--plugin-dir <installPath>` del plugin `mattpocock-skills`, para que los **Roles** sigan invocando sus skills por nombre.
2. **El plugin llega por `--plugin-dir`, sin copiarse.** El `installPath` sale de `claude plugin list --json`, el mismo que ya lee `Runtime.Check`, corrido en el directorio de la invocación: la entrada activa de `mattpocock-skills`, la de la versión probada si hay más de una activa y si no la primera. Sin ninguna activa, el adapter no lanza `claude` y la invocación falla sin más **Attempts**, como un runtime que no arranca; el preflight ya lo frena antes con su arreglo. Una entrada activa sin `installPath` (un `claude` viejo o un formato que cambió) es la misma falla.
3. **Un `.mcp.json` opcional en la raíz del cliente** declara los servidores MCP de los **Atomic Agents**. Si existe en el directorio de la invocación, el adapter agrega `--mcp-config <ruta absoluta>`; si no, el **Atomic Agent** corre sin MCP. Es una pieza opcional del [contrato del cliente](0003-client-contract.md), propia del runtime `claude`, y no lleva template: no hay nada que completar en un archivo que puede no existir. `factory-doctor` en el checkout y el preflight sobre la base del **Run** lo validan: si existe y no es un objeto JSON con un objeto `mcpServers`, es una falla con su arreglo.

## Por qué

- **El contexto de un Atomic Agent lo define la factory, no la máquina.** Dos HumanEngineers que corren el mismo issue tienen que darle a cada **Role** las mismas herramientas.
- **Lo personal se paga en cada invocación.** Pesa más en los **Roles** cortos: en el **PR Writer** era más del 90 % del consumo.
- **El cliente sigue pudiendo dar herramientas.** Un `.mcp.json` versionado en el repo es explícito, viaja con la rama base y cualquiera lo revisa.

## Opciones consideradas

| Opción | Por qué se descartó |
| --- | --- |
| `--bare` | Exige `ANTHROPIC_API_KEY` y no lee el login OAuth: con la cuenta de claude.ai falla con «Not logged in». |
| `--exclude-dynamic-system-prompt-sections` | Mejora el cache entre usuarios distintos, no el de un solo usuario, que es el que paga cada **Run**. |
| `--disable-slash-commands` | Apaga los skills que invocan los **Roles**. |
| `local` en `--setting-sources` | `.claude/settings.local.json` es personal: es justo lo que se quiere dejar afuera. |
| Copiar `mattpocock-skills` dentro de `factory/` | Habría que mantener la copia al día y la factory dejaría de usar el plugin tal como lo publica su autor. Ya lo descartaba la decisión 9 del [ADR 0001](0001-deterministic-driver-and-atomic-agents.md). |
| Un template de `.mcp.json` | Es opcional: un template vacío no aporta nada y uno con servidores los sumaría a cada invocación de cada cliente. |

## Consecuencias

- **El plugin se sigue instalando en el `claude` del HumanEngineer**, y `factory-doctor` y el preflight lo siguen comprobando. Lo que cambia es que llega explícito y solo, sin los demás plugins.
- **Cada servidor de `.mcp.json` suma contexto a cada invocación**, de cada **Role** y de cada subagente. Un cliente declara solo los que necesitan los **Atomic Agents**.
- **Fuera de alcance:** el piso de ≈31k tokens del system prompt y las tools de Claude Code, los plugins que trae la app y que estos flags no cortan, y MCP en los runtimes que no son `claude`.
- **El «después» de la medición no es un test:** se compara con el evento `init` y el primer turno del transcript de un **Run**.
