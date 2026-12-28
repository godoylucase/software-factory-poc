# Seguridad

## Cómo avisar de una falla

Si encontrás una falla de seguridad, avisá por el [reporte privado de GitHub](https://docs.github.com/es/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability): en la pestaña **Security** del repo, **Report a vulnerability**. No abras un issue ni la cuentes en público.

Leemos cada reporte, pero no prometemos plazos de respuesta ni de arreglo.

## Qué no protege la factory hoy

- **Un Run ejecuta código con los permisos de quien lo lanza, sin sandbox.** Los **Atomic Agents** y el **Gate** corren en su máquina, con su usuario, sus credenciales de `gh` y de git, y su login de `claude`. Un issue escrito con mala intención puede llevar a que se ejecute código que haga cualquier cosa que esa persona pueda hacer.
- **La rama de un Run se publica antes de que una persona mire el diff.** El **Driver** pushea la rama y abre el PR en draft durante el **Run**; la review humana llega después, antes del merge.

Por eso, usá la factory solo con issues escritos por gente de confianza.
