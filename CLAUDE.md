# CLAUDE.md

Este archivo da guía a Claude Code (claude.ai/code) al trabajar con código en este repositorio.

## Comandos

```bash
make run             # go run ./cmd/finanzas
make build           # compila binario a bin/
make test            # go test ./...
make lint            # go vet ./... + make arch
make ci              # fmt-check + tidy-check + lint + coverage + build (paridad con el pipeline)
make golangci        # golangci-lint v2 (.golangci.yml); también corre en CI
make arch            # verifica que domain/application/port no importen gin/gorm/config/httpx
make fmt             # go fmt ./...
make coverage        # test con -race + reporte de cobertura, falla si total < 35%
make migrate-up      # aplica las migraciones pendientes
make migrate-down    # revierte la última migración
make migrate-status  # muestra qué migraciones están aplicadas
make migrate-reset   # revierte todas las migraciones
make migrate-create name=<algo>  # crea db/migrations/000NN_<algo>.sql
```

Test individual: `go test ./internal/users/application/... -run TestName -v`

Requiere Docker (`docker compose up -d`) para Postgres y Mailpit (SMTP local en `127.0.0.1:1025`, correos visibles en http://localhost:8025), y archivo `.env` (ver `.env.template`) — `config.LoadConfig()` llama `godotenv.Load()` y hace `log.Fatal` si falta `.env`. Además el servidor no arranca sin `VERIFICATION_CODE_KEY` y `RATE_LIMIT_KEY` (distintas, ≥ 32 bytes, sin default: `openssl rand -hex 32`) ni sin `SMTP_HOST`, `SMTP_PORT` y `SMTP_FROM`. Con `APP_ENV=production` exige también `TRUSTED_PROXIES` (`none` si no hay proxy).

### Migraciones

Las migraciones viven en `db/migrations/*.sql`, numeradas secuencialmente (`00001_...`, `00002_...`) y se aplican con `goose` (`github.com/pressly/goose/v3`) a través de `cmd/migrate` — no hay `AutoMigrate`, los structs GORM (`userModel`, `verificationModel`, ...) no son la fuente de verdad del esquema, las migraciones sí. `db/migrations.go` las embebe (`//go:embed migrations/*.sql`) para que el binario no dependa del disco.

**Regla dura: una migración ya mergeada a `main` no se edita nunca.** Un cambio de esquema posterior siempre es un archivo nuevo con número mayor (`make migrate-create name=algo`), con su bloque `-- +goose Down` para poder revertirlo. Editar una migración vieja deja bases ya creadas con un esquema que el archivo ya no describe, sin forma de detectarlo.

## Flujo de trabajo

- Rama desde `main` con prefijo (`feat/`, `fix/`, `docs/`, `chore/`, `ci/`...); PR con título Conventional Commits (squash merge). Ver `CONTRIBUTING.md`.
- `main` solo acepta PRs con el check `CI OK` en verde (agrega Lint, Test, Build, Vulnerabilidades, Migraciones).
- Acciones de GitHub fijadas por SHA con comentario de versión; Dependabot las actualiza.
- Producto: visión, alcance (CAP-xx, HU-xx), glosario y modelo de datos en `Docs/producto/`. Usar los términos del glosario.
- Specs en `specs/NN-slug.md`: `/spec` las diseña (Borrador), una persona las aprueba, `/spec-impl` las implementa en `<tipo>/spec-NN-slug` y abre el PR. Skills en `.claude/skills/`; ciclo y Listo/Terminado en `specs/README.md`. Nunca cambiar una spec a `Aprobado` ni hacer merge: lo hace la persona.
- Vulnerabilidades: nunca en issues públicos ni en docs commiteados con detalle explotable; van a un Security Advisory privado.

## Arquitectura

Arquitectura hexagonal (puertos y adaptadores) modular en Go, por módulo bajo `internal/<modulo>/`:

```
internal/<modulo>/
  domain/               # entidad pura + sentinelas de error; sin tags json/gorm, sin uuid.Nil como "válido"
  port/in/               # puerto de entrada: interfaz <Modulo>Service + Commands/Queries que consume el adaptador in
  port/out/               # puertos de salida: interfaces que consume application (Repository, PasswordHasher, SessionRepository...)
  application/            # implementa port/in; depende SOLO de port/out — nunca de gin, gorm, config ni httpx
  adapter/in/http/         # handlers Gin + DTOs + routes + traducción de errores de dominio a httpx.AppError
  adapter/out/postgres/    # implementa port/out contra GORM; tiene su propio modelo de DB + mappers toDomain/toModel
  <modulo>_module.go       # composition root del módulo: arma adapter/out -> application -> adapter/in
```

Módulos existentes: `auth`, `users`, `verification`. Regla verificada por `make arch`: **`domain`, `port/*` y `application` nunca importan `gin`, `gorm`, `finanzas-api/config` ni `internal/httpx`** — esas dependencias están confinadas a `adapter/*`. Al agregar una funcionalidad: definir/extender el puerto primero (`port/in` si es una operación nueva expuesta, `port/out` si es una dependencia externa nueva), implementar en `application`, exponer vía `adapter/in/http`.

`cmd/finanzas/main.go` es el composition root general: carga config, abre la DB, construye los adaptadores de seguridad compartidos (`security.NewBcryptHasher`, `security.NewSessionTokens`), construye cada `<modulo>.NewModule(db, ...)` y registra sus rutas. Los módulos se construyen y se registran en `registerRoutes` (`cmd/finanzas/routes.go`), que también usan las pruebas. Para agregar un módulo nuevo, seguir este mismo patrón y registrarlo ahí.

**Cómo `auth` lee usuarios sin acoplarse a `users`:** `auth` NO reutiliza el repositorio de `users`. Tiene su propio adaptador de salida read-only (`internal/auth/adapter/out/postgres/user_credentials_repository.go`) con una proyección de 6 columnas sobre la misma tabla `users` — la fuente de verdad del esquema sigue siendo `db/migrations/users.sql`. Es el patrón a replicar si otro módulo necesita leer datos de un módulo distinto: un adaptador de salida propio, nunca importar el paquete de infraestructura ajeno. `verification` lo replica en `internal/verification/adapter/out/postgres/user_lookup.go`. `auth` solo escribe su propia tabla, `sessions`; de `users` únicamente lee.

**Cuando un módulo necesita *escribir* en otro:** nunca directo a la tabla ajena. El módulo dueño expone la operación en su `port/in` (sin ruta HTTP si es interna) y el otro la consume con un `port/out` propio que `main` conecta. Ejemplo (SPEC 02): `verification` marca el correo verificado vía `out.EmailConfirmer`, que satisface `users.Service.MarkEmailVerified`; y `users` inicia la verificación al registrar vía `out.EmailVerificationStarter`, que satisface `verification.Service`. Como se necesitan mutuamente, `cmd/finanzas/main.go` rompe el ciclo construyendo `verification` con un `emailConfirmerFunc` que delega en `userModule`, asignado justo después. Si además hay que traducir errores entre módulos, el adaptador vive en `cmd/finanzas` (`email_change_adapter.go`, SPEC 03; `password_reset_adapter.go`, SPEC 06): ningún módulo importa al otro.

**El correo de un usuario existente** solo cambia en `users.ConfirmEmailChange`, tras confirmar un código (SPEC 03). `UserRepository.Update` no escribe la columna `email`; la única escritura es `ChangeEmail`. `Update` tampoco escribe `email_verified_at`, para no deshacer una verificación simultánea: la llenan `MarkEmailVerified`, `ChangeEmail` y `SetPassword`.

**La contraseña de un usuario existente** solo cambia en `users.ResetPassword`, tras validar un código enviado a su correo (SPEC 06). `Update` tampoco escribe la columna `password`; la única escritura es `SetPassword`, que además marca el correo como verificado si no lo estaba. El orden de `ResetPassword` es parte de la seguridad: valida el código sin gastarlo, aplica la política que depende del nombre, gasta el código, cierra todas las sesiones y solo entonces cambia la contraseña. Las rutas son públicas y responden igual exista o no el correo.

**La moneda principal de un usuario existente** solo cambia en `users.UpdatePreferences`, y solo la cambia el propio usuario (SPEC 07). `Update` no escribe la columna `main_currency`; la única escritura es `SetMainCurrency`. Un admin puede leerla en `GET /api/v1/users/:id/preferences`, pero el perfil y el listado de usuarios no la incluyen.

**El guard de auth** (`internal/auth/adapter/in/http/auth_guard.go`, tipo `Guard`) recibe por constructor un `Authenticator`, que satisface el servicio de `auth`. En cada petición busca la sesión en la base junto con el estado y el rol **actuales** del usuario, y deja en el contexto `CtxUserID`, `CtxUserRole` y `CtxSessionID`. Un token que no sirve da siempre el mismo `401`; si la base falla, `500` y no deja pasar. `Module.Guard()` lo expone como `httpx.AuthGuard` (`type AuthGuard func(roles ...string) gin.HandlerFunc`, definido en `internal/httpx/gin.go`), que es lo que otros módulos reciben para proteger sus rutas sin importar `auth` — solo importan `httpx`.

**Sesiones** (SPEC 04): una fila en `sessions` por cada inicio de sesión. El token son 32 bytes aleatorios y solo se guarda su SHA-256; cerrar una sesión borra la fila. Vence a los 7 días sin uso y a los 30 días de creada (constantes en `internal/auth/domain/session.go`). Un módulo que necesite cerrar sesiones define su propio `port/out` y `main` le pasa `authModule.Service`, como `users/port/out.SessionRevoker`: cambiar el correo cierra las demás; recuperar la contraseña, desactivar o eliminar a un usuario las cierra todas.

**Quién tiene la sesión** (SPEC 09): el login devuelve `token` y `user_id`, y `GET /api/v1/users/me` devuelve el perfil con el mismo formato que `GET /api/v1/users/:id`. El id sale siempre del actor de la sesión, nunca de la petición. `me` solo existe en esa ruta; las demás usan `:id`.

### Piezas transversales

- `config/env.config.go` — config tipada desde variables de entorno (`Database`, `Server`, `App`, `SMTP`, `Verification`, `RateLimit`, `Docs`). Solo `main.go` la importa; ningún módulo la conoce.
- `internal/shared/db/postgres.go` — setup de conexión GORM Postgres (`NewPostgresDB`), usado solo por `main.go`.
- `internal/shared/security/bcrypt_hasher.go` — `BcryptHasher` implementa a la vez `users/port/out.PasswordHasher` (`Hash`) y `auth/port/out.PasswordVerifier` (`Matches`); se construye una sola vez en `main.go` y se inyecta en ambos módulos.
- `internal/shared/security/session_tokens.go` — `SessionTokens` implementa `auth/port/out.SessionTokens`: genera el token de sesión con `crypto/rand` y calcula el SHA-256 que se persiste. No guarda ningún secreto. El token en claro solo aparece en la respuesta del login; nunca se loguea.
- `internal/shared/security/hmac_code_generator.go` — `HMACCodeGenerator` implementa `verification/port/out.CodeGenerator`: códigos de 6 dígitos con `crypto/rand`, persistidos como `hex(HMAC-SHA256(VERIFICATION_CODE_KEY, userID ":" code))`, comparados con `hmac.Equal`. El código en claro nunca se guarda ni se loguea.
- `internal/shared/email/` — `SMTPSender` (`net/smtp`, STARTTLS obligatorio salvo `APP_ENV=development`, donde solo acepta texto plano hacia loopback; rechaza CR/LF en cabeceras) y `AsyncSender`, que lo envuelve para que la respuesta HTTP no espere al SMTP y loguea fallas sin destinatario ni código. Envía los códigos (verificación, cambio de correo y recuperación de contraseña) y los avisos de cambio de correo y de contraseña.
- `internal/httpx/apperr.go` + `internal/httpx/gin.go` — `AppError` (status/code/message/fields) con factories (`httpx.BadRequest`, `httpx.NotFound`, `httpx.Conflict`, `httpx.Validation`, etc.) y su adaptador Gin: `httpx.Abort(c, err)` escribe el envelope `{"error":{"code","message","fields"}}` y nunca filtra el mensaje interno de un error 5xx (solo lo loguea server-side); `httpx.BindJSON(c, &dst)` hace bind + valida, respondiendo 422 con `fields` poblados o 400 si el body no es JSON.
- `internal/shared/money/` — tipo `Currency` (SPEC 07): las monedas admitidas (COP, USD, EUR), la moneda por defecto y `ParseCurrency`. Solo usa la librería estándar: `domain` y `application` pueden importarlo. La base valida solo la forma del código, así que agregar una moneda no exige migración; quitar una sí, para reasignar a sus usuarios.

### Topes de intentos (SPEC 05)

Login, registro, contraseña actual y códigos (también los de recuperación) tienen topes por IP y por cuenta. Al pasarlos responden `429 rate_limited` con `Retry-After`.

- `internal/shared/attempts/` — reglas (`rules.go`) y tipos, solo con la librería estándar: `application` sí puede importarlo. `IPSubject` y `EmailSubject` normalizan lo que se cuenta.
- `internal/shared/attempts/postgres/` — `Limiter`, que cuenta en la tabla `attempt_counters`. Es infraestructura y `make arch` impide importarla desde el núcleo. Las claves se guardan como HMAC con `RATE_LIMIT_KEY`; los logs solo llevan el nombre de la regla.

Para limitar una acción nueva:

1. Agregar la regla a `rules.go` y a la tabla de su prueba.
2. Usar el `port/out.AttemptLimiter` del módulo en el caso de uso, y pasar `c.ClientIP()` en el comando como `ClientIP`.
3. Llamar a `Take` **antes** de hacer el trabajo o de consultar si algo existe. Si solo cuentan los fallos, llamar a `GiveBack` al acertar: contar después dejaría pasar peticiones simultáneas.
4. Traducir `*attempts.LimitError` con `httpx.RateLimited` en el `toAppError` del módulo.

En local, `DELETE FROM attempt_counters` reinicia todos los topes.

### Ruteo

Todas las rutas se montan bajo `/api/v1` directamente en el `*gin.Engine` compartido en `main.go`. La protección de rutas se aplica por ruta vía `guard("rol1", "rol2")` (tipo `httpx.AuthGuard`) pasado a cada `Setup<Modulo>Routes`/`RegisterRoutes`.

### Catálogo de la API (SPEC 08)

`internal/apidocs/openapi.yaml` describe todas las rutas de `/api/v1`, escrito a mano en OpenAPI 3.0.3. **Toda ruta nueva o cambiada se actualiza ahí en el mismo PR**; si no, las pruebas fallan y dicen qué falta.

- `cmd/finanzas/routes_test.go` compara las rutas registradas con las del catálogo, y cuáles exigen sesión. No comprueba los roles: eso va en las pruebas de cada módulo.
- `internal/<modulo>/adapter/in/http/contract_test.go` envía peticiones a los handlers reales y valida cada respuesta. Todo código documentado necesita un caso. Un módulo nuevo usa su propio tag y su suite: `apidocstest.NewSuite(t, "<modulo>")`, `Send` por caso y `CheckComplete` al final.
- Los esquemas de respuesta llevan `additionalProperties: false`: un campo sin documentar hace fallar la prueba, y eso también detecta un dato expuesto por error.
- El archivo es legible por quien tenga acceso a `/docs`: sin secretos, datos reales ni notas sobre debilidades. Los correos de ejemplo son `@ejemplo.co`.
- `postman/finanzas-go.postman_collection.json` tiene una petición por cada operación del catálogo. `internal/apidocs/postman_test.go` falla si falta o sobra alguna, si no coincide cuáles son públicas o si envía campos que no existen. Se versiona solo con datos ficticios y sin token.
- `/docs` se sirve solo con `API_DOCS=true`, y el servidor no arranca si además `APP_ENV=production`. No relajar su CSP. Al cambiar la versión de Swagger UI, cambian a la vez la URL y el `integrity` en `index.html`, `swaggerUICDN` en `apidocs.go` y la prueba.
- `internal/apidocs/apidocstest` y `kin-openapi` solo los importan archivos `_test.go`: no entran al binario.

### IDs y errores

- `User.ID` es un `google/uuid.UUID` directo en el dominio (no un tipo propio envuelto) — deliberado: evita el riesgo de que GORM pierda `driver.Valuer` al mapear la PK. Los adaptadores de salida siempre usan `.Where("id = ?", id)` explícito, nunca la condición posicional `First(&m, id)`.
- Los repositorios traducen `gorm.ErrRecordNotFound` a un sentinel de dominio (p.ej. `domain.ErrUserNotFound`) **dentro del adaptador de salida**; `application` y `adapter/in/http` nunca ven un error de GORM directamente.
