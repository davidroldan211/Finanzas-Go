# SPEC 08 — Catálogo de la API con OpenAPI

> **Estado:** Implementado
> **Tipo:** feat
> **Depende de:** SPEC 01, SPEC 02, SPEC 03, SPEC 04, SPEC 05, SPEC 06, SPEC 07
> **Historias:** —
> **Capacidades:** —
> **Fecha:** 2027-01-01
> **Objetivo:** Que quien desarrolla tenga en `/docs` el catálogo de todos los endpoints, pueda probarlos en local y el CI lo mantenga al día.

## 1. Por qué existe esta spec

La API tiene 16 endpoints y ninguna referencia única: para saber qué recibe o responde uno hay que leer su spec o su código. Probarlos en local exige armar cada petición a mano.

Es una tarea técnica, así que no cubre ninguna historia del alcance. Sirve a quien desarrolla la API y, más adelante, a quien haga el frontend.

Se hace antes de Cuentas para que las rutas que guardan dinero nazcan con su catálogo.

**Requisito previo:** el issue #44, en su propio PR. Los `422` por campos ausentes nombran mal los campos compuestos, y el catálogo debe describir los nombres correctos.

## 2. Alcance

**Entra:**

- `internal/apidocs/openapi.yaml`, escrito a mano en OpenAPI 3.0.3. Describe los 16 endpoints: cuerpos, respuestas, errores y cuáles exigen sesión.
- `GET /docs`: Swagger UI, para leer el catálogo y enviar peticiones a la API local.
- `GET /docs/openapi.yaml`: el archivo, para importarlo en otra herramienta.
- `API_DOCS`, apagada por defecto. Sin ella, `/docs` no existe.
- Pruebas que fallan en el CI si el catálogo no coincide con las rutas o con las respuestas reales.

**Fuera de alcance (para specs futuras):**

- Publicar el catálogo en producción o en un sitio aparte.
- Generar código a partir del archivo: cliente, tipos o handlers.
- Validar contra el catálogo las peticiones de la API en ejecución.
- Una colección de Bruno o Postman con flujos guardados.
- Cambiar el comportamiento de cualquier endpoint.

## 3. Modelo de datos

Esta spec no introduce datos persistentes ni migraciones.

### Paquete — `internal/apidocs/`

No es un módulo de negocio: no tiene dominio ni casos de uso. Solo lo importan `cmd/finanzas` y las pruebas.

| Archivo | Contenido |
| --- | --- |
| `openapi.yaml` | El catálogo |
| `index.html`, `init.js` | La página que carga Swagger UI |
| `apidocs.go` | `Spec() []byte` y `RegisterRoutes(router *gin.Engine)`, con los archivos embebidos |
| `apidocstest/` | `Validate`, la ayuda para las pruebas de contrato. Solo la importan archivos `_test.go` |

### Configuración — `config/env.config.go`

```go
type DocsConfig struct {
	Enabled bool // API_DOCS
}
```

| `API_DOCS` | Resultado |
| --- | --- |
| Ausente, vacía o `false` | `/docs` no se registra |
| `true`, con `APP_ENV` distinto de `production` | `/docs` disponible, y una línea en el log con su dirección |
| `true`, con `APP_ENV=production` | El servidor no arranca: `ErrDocsInProduction` |
| Cualquier otro valor | El servidor no arranca: `ErrInvalidDocsFlag` |

### Rutas

| Ruta | Respuesta |
| --- | --- |
| `GET /docs` | `200`, HTML |
| `GET /docs/init.js` | `200`, JavaScript |
| `GET /docs/openapi.yaml` | `200`, `application/yaml` |

Las tres son públicas y quedan fuera de `/api/v1`. Con `API_DOCS` apagada dan el mismo `404` que cualquier ruta inexistente.

### Página

- Carga `swagger-ui-dist` 5.36.0 desde `cdn.jsdelivr.net`, con versión exacta. Cada archivo lleva `integrity` (SHA-384) y `crossorigin="anonymous"`.
- `validatorUrl: null`. Por defecto, Swagger UI puede enviar la dirección del catálogo a un validador en internet.
- `persistAuthorization: false`. El token pegado en "Authorize" se pierde al recargar.
- Cabeceras:
  - `Content-Security-Policy`: scripts solo propios y de la ruta exacta de esa versión en el CDN; conexiones solo a la propia API; sin marcos.
  - `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` y `Cache-Control: no-store`.

### Catálogo

- Un tag por módulo: `auth`, `users`, `verification`.
- Seguridad `bearerAuth` en las rutas con sesión. Las públicas declaran `security: []`.
- Componentes compartidos para el cuerpo de error y para `400`, `401`, `403`, `404`, `422`, `429` (con `Retry-After`) y `500`.
- Todo esquema de respuesta lleva `additionalProperties: false`, salvo `fields`, que es un mapa. Una respuesta con un campo no documentado falla la prueba.
- Las respuestas uniformes se describen como tales. Por ejemplo: `202` exista o no el correo.
- Ejemplos con datos ficticios del dominio `ejemplo.co`.
- Nombres y textos con los términos del glosario.

### `cmd/finanzas/main.go`

El registro de rutas pasa a una función, `registerRoutes`, que usan `main` y la prueba. Así, un módulo nuevo que se registre ahí queda cubierto sin tocar la prueba.

## 4. Impacto en seguridad

- **Datos que toca:** ninguno de usuarios. El catálogo describe la API, no contiene datos.
- **Quién puede acceder:** quien alcance una API con `API_DOCS=true`. En producción, nadie.
- **Escenarios de SEC-0:**
  - A8 (dependencias): `kin-openapi`, solo en pruebas, y Swagger UI desde un CDN.
  - A13 (sesión robada): en la página se pega un token real de la API local.
  - A14 (información interna): el catálogo muestra el mapa completo de la API.
- **Controles:**
  - C1. `/docs` está apagado por defecto, y olvidar cualquier variable no lo enciende.
  - C2. Con `APP_ENV=production` no se puede encender: el servidor no arranca.
  - C3. Los archivos de Swagger UI tienen versión exacta y hash. El navegador rechaza uno alterado.
  - C4. La CSP impide que la página cargue otros scripts, envíe datos a otro servidor o se muestre en un marco.
  - C5. El token no se guarda en el navegador, y el catálogo no se envía a un validador externo.
  - C6. El catálogo no contiene secretos, datos reales ni notas internas sobre debilidades.
  - C7. El binario de la API no incluye `kin-openapi`.
  - C8. Una respuesta real con un campo no documentado falla la prueba. Ayuda a detectar un dato expuesto por error.
- **Datos nuevos que se piden:** ninguno.
- **Dependencias nuevas:**
  - `github.com/getkin/kin-openapi`, solo en pruebas. Lee el catálogo y valida respuestas contra él.
  - `swagger-ui-dist` 5.36.0 (Apache-2.0), cargada por el navegador. No entra al repo ni a `go.mod`.

## 5. Plan de implementación

1. **Configuración** — Agregar `DocsConfig`, los dos errores y `API_DOCS` en `.env.template`. Pruebas: la tabla de la sección 3 (C1, C2).

2. **Registro de rutas** — Extraer `registerRoutes` en `cmd/finanzas`. No cambia ninguna ruta. Prueba: registra las 16 actuales.

3. **Ayuda de pruebas y catálogo de `auth` y `verification`** — Crear `openapi.yaml` con los componentes compartidos y esas 5 rutas. Crear `apidocstest.Validate`. Pruebas:
   - El archivo es OpenAPI válido.
   - Contrato: cada código documentado de cada ruta tiene un caso con el handler real, y la respuesta cumple el esquema (C8).
   - `Validate` falla con un campo de más, uno de menos y un código no documentado.

4. **Catálogo de `users`** — Agregar las 11 rutas restantes, con las mismas pruebas de contrato.

5. **Comparación de rutas** — Prueba en `cmd/finanzas`: las rutas de `/api/v1` registradas y las del catálogo son las mismas, con método y parámetros. También coincide cuáles exigen sesión. El mensaje de falla dice qué ruta falta o sobra, y dónde agregarla.

6. **Página `/docs`** — Crear `index.html`, `init.js` y `RegisterRoutes`, y conectarlos en `main` según `API_DOCS`. Pruebas:
   - Apagada, las tres rutas dan `404` (C1).
   - Encendida, responden con sus cabeceras (C4).
   - Todo archivo externo usa la versión exacta y lleva `integrity` (C3), y la configuración de C5 está presente.

7. **Documentación** — `README.md`: cómo encender `/docs` y probar una ruta con sesión. `CLAUDE.md`: el paquete y la regla de que toda ruta nueva se agrega al catálogo en el mismo PR.

## 6. Criterios de aceptación

- [x] `make ci` y `make golangci` pasan. (`golangci` en el CI si no está instalado en local)
- [x] El catálogo describe las 16 rutas de `/api/v1`, y es OpenAPI 3.0.3 válido. (prueba)
- [x] Quitar una ruta del catálogo, o registrar una sin documentarla, hace fallar las pruebas y nombra la ruta. (prueba manual en ambos sentidos)
- [x] Cada código de respuesta documentado tiene un caso de contrato con el handler real. (prueba)
- [x] Agregar un campo a una respuesta sin documentarlo hace fallar las pruebas. (C8; prueba de `Validate` y prueba manual)
- [x] Sin `API_DOCS`, las tres rutas de `/docs` responden `404`, también sin `APP_ENV`. (C1; prueba y prueba manual)
- [x] Con `APP_ENV=production` y `API_DOCS=true`, el servidor no arranca y dice por qué. (C2; prueba de config y prueba manual)
- [x] Con `API_DOCS=true`, desde `/docs` en el navegador se entra con `login`, se autoriza con el token y `GET /api/v1/users/{id}` responde `200`. (prueba manual)
- [x] El `integrity` de cada archivo coincide con el publicado en npm, y el navegador rechaza el archivo si el hash se altera. (C3; prueba manual)
- [x] La consola del navegador no muestra violaciones de CSP en uso normal, y la página no envía peticiones a servidores distintos del CDN y la API. (C4, C5; prueba manual)
- [x] Al recargar `/docs`, el token ya no está. (C5; prueba manual)
- [x] `go list -deps ./cmd/finanzas` no incluye `kin-openapi`. (C7; comando)
- [x] El catálogo no contiene secretos, correos fuera de `ejemplo.co` ni notas internas. (C6; revisión)
- [x] Ningún endpoint cambia de comportamiento: las pruebas existentes pasan sin cambiar lo que comprueban.

## 7. Decisiones

**Confirmadas por la persona (2027-01-01):**

- **Sí:** OpenAPI escrito a mano. No toca los handlers, cuyas respuestas exactas son controles de seguridad.
- **No:** anotaciones con swag. Son muchos comentarios por handler, y nada comprueba que digan la verdad.
- **No:** Huma. Obligaría a reescribir los 16 handlers.
- **No, por ahora:** Bruno. Sirve para flujos, no como catálogo. Puede importar este mismo archivo después.
- **Sí:** variable propia, apagada por defecto. `APP_ENV` vale `development` si falta, así que no sirve para decidirlo.
- **Sí:** Swagger UI desde un CDN, con versión exacta y hash. No agrega archivos grandes al repo ni dependencias al binario.
- **No:** copiar Swagger UI al repo, ni usar un contenedor aparte. Lo segundo exigiría habilitar CORS.
- **Sí:** comprobar en el CI las rutas y las respuestas reales.
- **Sí:** arreglar el issue #44 antes, en su propio PR.

**Técnicas, propuestas en esta spec (revisar al aprobar):**

- **Sí:** OpenAPI 3.0.3 y no 3.1. Es la versión con mejor soporte en `kin-openapi`, y la API no necesita nada de la 3.1.
- **Sí:** las pruebas de contrato usan los handlers reales con servicios de prueba. Así se puede provocar cada código, incluido el `500`, sin base de datos.
- **Sí:** `additionalProperties: false` en las respuestas. Obliga a documentar cada campo nuevo.
- **Sí:** un valor de `API_DOCS` distinto de `true` o `false` detiene el arranque. Evita creer que quedó apagado o encendido.
- **Sí:** el archivo viaja embebido también en el binario de producción, aunque no se sirva. Describe rutas, no contiene secretos.
- **Sí:** `/docs` fuera de `/api/v1` y del catálogo. No es parte de la API.

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| Mantener el archivo a mano cuesta tiempo en cada spec. | El CI dice exactamente qué falta. Los componentes compartidos dejan cada ruta en pocas líneas. |
| Las descripciones pueden quedar viejas aunque las pruebas pasen. | Las pruebas cubren rutas, códigos y esquemas, no los textos. Se revisan en cada PR. |
| "Try it out" ejecuta acciones reales, como eliminar un usuario. | Solo actúa sobre la API local, con los permisos del token que se pegue. |
| Sin internet, la página no carga. | El archivo sigue disponible en `/docs/openapi.yaml` y en el repo. |
| Un script del CDN lee el token pegado. | Versión exacta con hash, CSP que solo permite conectarse a la propia API, y uso solo en local. |

## Lo que **no** está en esta spec

- Catálogo en producción.
- Generación de código.
- Validación de peticiones en ejecución.
- Colecciones de Bruno o Postman.
- Cambios en el comportamiento de los endpoints.

Cada uno, si llega, va en su propia spec.
