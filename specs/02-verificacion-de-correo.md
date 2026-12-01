# SPEC 02 — Verificación de correo con código

> **Estado:** Implementado
> **Tipo:** feat
> **Depende de:** SPEC 01
> **Historias:** HU-02
> **Capacidades:** CAP-01
> **Fecha:** 2026-11-15
> **Objetivo:** Que un usuario nuevo confirme su correo con un código de 6 dígitos que recibe por email, y que no pueda iniciar sesión hasta confirmarlo.

## 1. Por qué existe esta spec

Resuelve el issue #9. El módulo `internal/verification` tiene la forma hexagonal pero no hace nada: `GenerateVerificationCode` devuelve `"", nil` y `POST /api/v1/verification/verify-email` responde 200 sin generar ni enviar nada.

SPEC 01 dejó lista la columna `users.email_verified_at` y dejó para esta spec el bloqueo del login. Esta spec completa la verificación:

- El registro genera y envía un código de verificación.
- La persona confirma el código y su correo queda verificado.
- Puede pedir un código nuevo.
- Sin correo verificado no puede iniciar sesión.

Toca tres módulos (`verification`, `users` y `auth`), que es el máximo razonable para una spec. Las partes que se mencionaron y no entran están en la sección 2.

**Término nuevo**, que se agrega al glosario en el Paso 2:

- **Código de verificación:** número de 6 dígitos de un solo uso que la app envía al correo del usuario para comprobar que el correo es suyo. Vence a los 15 minutos.

## 2. Alcance

**Entra:**

- Al crear un usuario nuevo, el registro inicia la verificación en el mismo proceso: genera un código, lo guarda hasheado y lo envía por correo.
- `POST /api/v1/verification/confirm` con `{email, code}` confirma el correo.
- `POST /api/v1/verification/resend` con `{email}` envía un código nuevo.
- Se elimina `POST /api/v1/verification/verify-email`.
- Política del código:
  - 6 dígitos generados con `crypto/rand`.
  - Vence a los 15 minutos.
  - Admite 5 intentos.
  - Se puede reenviar como mínimo cada 60 segundos.
  - Reenviar reemplaza el código anterior.
- El código se guarda como HMAC-SHA256 con una clave nueva, `VERIFICATION_CODE_KEY`.
- Envío de correo por SMTP con la librería estándar:
  - Asíncrono, para que la respuesta no espere al servidor SMTP.
  - STARTTLS obligatorio fuera de `development`.
- Mailpit en `docker-compose.yaml` para ver los correos en local.
- El login con contraseña correcta y correo sin verificar responde `403 email_not_verified`.
- Al confirmar, `users` marca `email_verified_at` mediante un puerto. `verification` nunca escribe la tabla `users`.

**Fuera de alcance (para specs futuras):**

- Avisar por correo al dueño de un correo ya registrado cuando alguien intenta registrarse con él (diferido por SPEC 01).
- Borrar los códigos vencidos (`CleanupExpiredCodes`).
- Limitador de peticiones para `confirm`, `resend`, registro y login (A4, A16).
- Elegir el proveedor SMTP de producción (antes de F6).
- Plantillas HTML, marca o idioma del correo. El correo es texto plano en español.
- Recuperar la contraseña por correo (HU-04). Reutilizará el adaptador SMTP.
- Migración que marque como verificados a los usuarios que ya existen.

## 3. Modelo de datos

**Migración** — `db/migrations/00005_unique_email_verification_per_user.sql` (nueva). Requiere la 00004 de SPEC 01.

```sql
-- +goose Up
CREATE UNIQUE INDEX ux_email_verifications_user_purpose
    ON email_verifications (user_id, purpose);

-- +goose Down
DROP INDEX IF EXISTS ux_email_verifications_user_purpose;
```

Cada usuario tiene a lo sumo un código por propósito. Reenviar actualiza esa fila; no inserta otra. La tabla nunca se escribió, así que no puede haber duplicados.

**Dominio** — `internal/verification/domain/verification.go`

```go
const (
	PurposeEmailVerification = "email_verification"
	CodeDigits     = 6
	CodeTTL        = 15 * time.Minute
	MaxAttempts    = 5
	ResendCooldown = 60 * time.Second
)

type Verification struct {
	ID            uuid.UUID
	UserID        uuid.UUID // nuevo: la columna ya existe (NOT NULL)
	Email         string
	Purpose       string    // nuevo: la columna ya existe (NOT NULL)
	CodeHash      string
	ExpiresAt     time.Time
	Attempts      int
	MaxAttempts   int
	CooldownUntil *time.Time // no se puede reenviar antes de esta hora
	UsedAt        *time.Time
	CreatedAt     time.Time
}

func NewVerification(userID uuid.UUID, email, codeHash string, now time.Time) *Verification
func (v *Verification) Renew(codeHash string, now time.Time) error // ErrResendTooSoon
func (v *Verification) CanConfirm(now time.Time) bool             // sin usar, vigente y con intentos
```

- `NewVerification` y `Renew` fijan `ExpiresAt = now + CodeTTL`, `CooldownUntil = now + ResendCooldown`, `Attempts = 0`, `MaxAttempts = MaxAttempts` y `UsedAt = nil`.
- Sentinelas en `domain/errors.go`:
  - `ErrInvalidCode` es la única que ve el cliente.
  - `ErrResendTooSoon`, `ErrVerificationNotFound`, `ErrAttemptsExhausted` y `ErrUserNotFound` son internas.

**Proyección read-only** — `internal/verification/domain/target.go`

```go
// Target es lo que verification necesita saber del usuario dueño de un correo.
type Target struct {
	UserID   uuid.UUID
	Email    string
	Verified bool // users.email_verified_at IS NOT NULL
}
```

**Puertos de entrada** — `internal/verification/port/in/verification_service.go` (reemplaza `GenerateVerificationCode`)

```go
type VerificationService interface {
	// Start lo llama el registro tras crear un usuario nuevo.
	Start(ctx context.Context, userID uuid.UUID, email string) error
	// Resend devuelve nil para correo desconocido, ya verificado o en cooldown.
	Resend(ctx context.Context, email string) error
	// Confirm devuelve ErrInvalidCode ante cualquier falla de negocio.
	Confirm(ctx context.Context, email, code string) error
}
```

**Puertos de salida** — `internal/verification/port/out/`

```go
type CodeGenerator interface {
	Generate() (string, error)                    // "000000"–"999999"
	Hash(userID uuid.UUID, code string) string     // hex(HMAC-SHA256(key, userID ":" code))
	Matches(userID uuid.UUID, code, hash string) bool // hmac.Equal
}

type EmailSender interface {
	SendVerificationCode(ctx context.Context, to, code string) error
}

type VerificationRepository interface { // reemplaza la interfaz actual
	FindByUser(ctx context.Context, userID uuid.UUID, purpose string) (*domain.Verification, error) // ErrVerificationNotFound
	Upsert(ctx context.Context, v *domain.Verification) error
	// IncrementAttempts hace UPDATE … SET attempts = attempts + 1
	// WHERE id = ? AND attempts < max_attempts RETURNING attempts.
	// Sin filas actualizadas devuelve ErrAttemptsExhausted.
	IncrementAttempts(ctx context.Context, id uuid.UUID) (int, error)
	MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error
}

type UserLookup interface { // proyección read-only de users, sin borrados
	FindByEmail(ctx context.Context, email string) (*domain.Target, error) // ErrUserNotFound
}

type EmailConfirmer interface { // lo satisface users en main
	MarkEmailVerified(ctx context.Context, userID uuid.UUID) error
}
```

**Adaptadores de salida de `verification`** — `internal/verification/adapter/out/postgres/`

- `verificationModel` agrega `UserID` y `Purpose`, con sus mappers.
- `verification_repository.go` implementa la interfaz nueva. `Upsert` usa `ON CONFLICT (user_id, purpose) DO UPDATE`.
- `user_lookup.go` es nuevo: proyección de `users` con `id`, `email` y `email_verified_at`, filtrada por `deleted_at IS NULL`. Sigue el patrón de `auth`.

**Adaptadores compartidos**

- `internal/shared/security/hmac_code_generator.go`: implementa `CodeGenerator`. El constructor exige una clave de 32 bytes o más.
- `internal/shared/email/smtp_sender.go`: implementa `EmailSender` con `net/smtp`.
  - Con `requireTLS`, exige STARTTLS (TLS 1.2 o más) y falla si el servidor no lo ofrece.
  - Sin `requireTLS`, solo permite texto plano hacia `localhost` o `127.0.0.1`.
  - Rechaza `\r` y `\n` en destinatario y asunto.
  - El cuerpo es texto plano: el código, que vence en 15 minutos y que, si no pidió el código, ignore el correo.
- `internal/shared/email/async_sender.go`: decorador de `EmailSender`.
  - Lanza el envío en una goroutine con su propio contexto de 10 segundos y devuelve `nil` de inmediato.
  - Si el envío falla, registra en el log el error sin destinatario ni código.

**`users`**

- `domain.User.MarkEmailVerified(now)` es idempotente: si ya tiene fecha, no la cambia.
- `port/in`: `UserService.MarkEmailVerified(ctx, userID) error`. No tiene ruta HTTP; solo lo conecta `main`.
- `port/out/email_verification_starter.go`: `EmailVerificationStarter` con `Start(ctx, userID, email) error`. `verification.in.VerificationService` lo satisface tal cual.
- `application.Create` llama a `Start` solo cuando guardó un usuario nuevo. Si `Start` falla, registra en el log el error con el `userID`, sin el correo, y devuelve `nil`.

**`auth`**

- `userCredentialsModel` agrega `EmailVerifiedAt *time.Time`.
- `Credentials` agrega `EmailVerified bool`.
- `domain.ErrEmailNotVerified` es un sentinel nuevo.
- `Login` revisa en este orden: contraseña (401), activo (401) y correo verificado (403 con código `email_not_verified`).

**Configuración** — `config/env.config.go`

```go
type SMTPConfig struct {
	Host, Username, Password, From string
	Port                           int
	RequireTLS                     bool // true salvo APP_ENV=development
}
type VerificationConfig struct {
	CodeKey string // VERIFICATION_CODE_KEY: obligatoria, >= 32 bytes, sin default
}
```

- `LoadConfig` devuelve error si falta `VERIFICATION_CODE_KEY` o tiene menos de 32 bytes, y si falta `SMTP_HOST`, `SMTP_PORT` o `SMTP_FROM`.
- `SMTP_USERNAME` y `SMTP_PASSWORD` pueden ir vacías (Mailpit).
- `.env.template` documenta las seis variables vacías.

**Contrato HTTP** — `internal/verification/adapter/in/http/`

| Ruta | Cuerpo | Éxito | Falla |
| --- | --- | --- | --- |
| `POST /api/v1/verification/confirm` | `{"email","code"}` | `200 {"message":"Correo confirmado. Ya puedes entrar."}` | `400 invalid_code "El código no es válido o ya venció. Pide uno nuevo."` |
| `POST /api/v1/verification/resend` | `{"email"}` | `202 {"message":"Si el correo tiene una cuenta pendiente de confirmar, te enviamos un código nuevo."}` | Solo `422` si falta `email`, o `500` genérico |
| `POST /api/v1/login` (cambia) | igual | igual | Nuevo `403 email_not_verified "Confirma tu correo para entrar."` |

Un campo ausente responde `422` (binding `required`). Un código con formato distinto de 6 dígitos cuenta como `invalid_code`, no como `422`.

## 4. Impacto en seguridad

- **Datos que toca:**
  - El código de verificación es una credencial (Restringido, SEC-0 §1).
  - Correo y `email_verified_at` son Confidenciales.
  - `VERIFICATION_CODE_KEY` y `SMTP_PASSWORD` son secretos de la plataforma (Restringido).
- **Quién puede acceder:**
  - `confirm` y `resend` son públicas: la persona todavía no puede iniciar sesión.
  - Ninguna respuesta revela si el correo existe ni en qué estado está.
  - `MarkEmailVerified` no tiene ruta HTTP.
- **Escenarios de SEC-0:**
  - A4 (fuerza bruta): 5 intentos por código y código de un solo uso.
  - A5 (enumeración): respuestas uniformes y envío asíncrono.
  - A6 y A7 (secretos): clave obligatoria, sin default y fuera del repositorio.
  - A13: el login exige correo verificado.
  - A14: no se filtran errores SMTP ni de base de datos.
  - SEC-3: "códigos de un solo uso con expiración y límite de intentos".
- **Controles:**
  - C1. El código sale de `crypto/rand` (6 dígitos) y se guarda solo como `HMAC-SHA256(VERIFICATION_CODE_KEY, userID ":" code)`. La comparación usa `hmac.Equal`.
  - C2. El código en claro solo aparece en el cuerpo del correo. Nunca en respuestas, logs ni base de datos.
  - C3. `Confirm` devuelve `ErrInvalidCode` en todos estos casos, y el handler responde siempre el mismo `400`:
    - correo desconocido o de un usuario eliminado;
    - correo ya verificado;
    - sin código, o código vencido, usado o agotado;
    - formato inválido;
    - código incorrecto.
  - C4. El intento se cuenta con un `UPDATE` atómico antes de comparar. Pasados 5 intentos, ni el código correcto confirma.
  - C5. El código vence a los 15 minutos y un código usado no se puede reutilizar.
  - C6. `Resend` siempre termina en `202`. Respeta el cooldown de 60 segundos en silencio, y el código anterior deja de servir.
  - C7. Solo un usuario recién guardado dispara `Start`, nunca un correo existente. El envío es asíncrono, y una falla de `Start` o del SMTP no cambia la respuesta del registro. Los logs llevan el `userID`, nunca el correo ni el código.
  - C8. El login responde `403 email_not_verified` solo después de validar la contraseña. Con una contraseña incorrecta sigue el `401` genérico.
  - C9. El servidor no arranca sin `VERIFICATION_CODE_KEY` o con menos de 32 bytes. No hay valor por defecto.
  - C10. Fuera de `development`, el adaptador SMTP exige STARTTLS. En `development`, el texto plano solo se permite hacia `localhost` o `127.0.0.1`.
  - C11. El adaptador SMTP rechaza `\r` y `\n` en el destinatario y el asunto (inyección de cabeceras).
  - C12. `verification` marca el correo solo a través de `EmailConfirmer`, que implementa `users`, y nunca escribe en la tabla `users`. `UserLookup` excluye a los usuarios eliminados.
  - C13. Mailpit publica sus puertos solo en `127.0.0.1`.
- **Datos nuevos que se piden:** ninguno. El código es una credencial temporal, no un dato personal.
- **Dependencias nuevas:**
  - Ninguna de Go: `net/smtp`, `crypto/hmac`, `crypto/rand` y `crypto/tls` son de la librería estándar.
  - La imagen `axllent/mailpit`, con versión fijada, solo para local.

## 5. Plan de implementación

1. **Migración** — Crear `00005_unique_email_verification_per_user.sql` con `make migrate-create`. Verificación: `make migrate-up`, `make migrate-down` y `make migrate-up` contra el Postgres local.

2. **Glosario y dominio de `verification`** — Agregar "Código de verificación" a `Docs/producto/glosario.md`. En el dominio:
   - Agregar `UserID` y `Purpose` a `Verification`, con las constantes y los sentinelas de la sección 3.
   - Implementar `NewVerification`, `Renew` y `CanConfirm`.
   - Agregar `UserID` y `Purpose` a `verificationModel` y a sus mappers.

   Pruebas de dominio:
   - `Renew` antes de `CooldownUntil` devuelve `ErrResendTooSoon` y no cambia nada.
   - `Renew` después del cooldown reinicia intentos, vencimiento y `UsedAt`.
   - `CanConfirm` es falso si el código está vencido, usado o con 5 intentos.

   Prueba de mappers: `UserID` y `Purpose` hacen ida y vuelta.

3. **Generador de códigos** — `internal/shared/security/hmac_code_generator.go`. Pruebas:
   - Una clave de 31 bytes da error en el constructor.
   - `Generate` siempre devuelve 6 dígitos; 1.000 llamadas no dan otro formato.
   - `Hash` es determinista, distinto para otro `userID` y distinto para otra clave.
   - `Matches` acepta el código correcto y rechaza otro código u otro `userID`.

4. **Puertos de salida y adaptadores Postgres de `verification`** — Reemplazar `out.VerificationRepository` y agregar `CodeGenerator`, `EmailSender`, `UserLookup` y `EmailConfirmer`. Implementar el repositorio nuevo y `user_lookup.go`.

   La aplicación actual no llama al repositorio, así que sigue compilando. Pruebas:
   - Mappers de la proyección `Target`.
   - `ErrRecordNotFound` se traduce a `ErrVerificationNotFound` y a `ErrUserNotFound`.

5. **Adaptador SMTP** — `internal/shared/email/smtp_sender.go` y `async_sender.go`. Pruebas:
   - El mensaje armado tiene destinatario, asunto, `Content-Type: text/plain; charset=UTF-8` y el código en el cuerpo.
   - Un destinatario con `\r\n` da error sin conectar (C11).
   - Contra un servidor SMTP falso con `net.Listen` que no ofrece STARTTLS, `requireTLS` falla (C10).
   - Sin `requireTLS`, un host distinto de `localhost` o `127.0.0.1` da error antes de conectar (C10).
   - `AsyncSender` devuelve antes de que termine un envío bloqueado.
   - Un error del envío se registra sin el destinatario ni el código (C2, C7).

6. **Configuración y entorno local** — Agregar `SMTPConfig` y `VerificationConfig` a `config/env.config.go`, las seis variables a `.env.template` y el servicio `mailpit` a `docker-compose.yaml`, con los puertos 1025 y 8025 en `127.0.0.1`. `main` todavía no usa nada de esto.

   Pruebas en `config/env.config_test.go`: falta la clave, la clave tiene 31 bytes o falta `SMTP_HOST`, y en los tres casos da error (C9). `RequireTLS` es falso solo con `APP_ENV=development`.

7. **`users`: marcar el correo verificado** — Agregar `User.MarkEmailVerified(now)`, `UserService.MarkEmailVerified(ctx, userID)` y su implementación con `FindByID` y `Update`. Pruebas:
   - Un usuario sin verificar queda con fecha.
   - Si ya tenía fecha, no cambia.
   - Un ID inexistente devuelve `ErrUserNotFound`.

8. **Aplicación, rutas y composition root de `verification`** — Reemplazar `in.VerificationService` por `Start`, `Resend` y `Confirm` y reescribir la aplicación. Reemplazar `verify-email` por `confirm` y `resend` en el handler. `NewVerificationModule(db, codes, sender, confirmer)` recibe sus dependencias.

   En `main`:
   - Construir `HMACCodeGenerator` y `AsyncSender(SMTPSender)`.
   - Pasar un `EmailConfirmer` que delega en `userModule.Service`.
   - Cambiar `panic` por `log.Fatal` si la config falla.

   Pruebas de aplicación con stubs:
   - Cada caso de C3 devuelve `ErrInvalidCode`.
   - El orden de `Confirm` es incrementar, luego comparar y luego `MarkEmailVerified` antes de `MarkUsed` (C4, C12).
   - `IncrementAttempts` con `ErrAttemptsExhausted` da `ErrInvalidCode` aunque el código sea correcto (C4).
   - `Resend` con correo desconocido, ya verificado o en cooldown devuelve `nil` sin enviar (C6).
   - `Start` y `Resend` guardan el hash, nunca el código, y pasan el código solo a `EmailSender` (C1, C2).

   Pruebas de handler:
   - Todas las fallas de `confirm` dan el mismo cuerpo `400` byte a byte.
   - `resend` responde `202` igual en los tres casos.

9. **`users`: iniciar la verificación en el registro** — Agregar `out.EmailVerificationStarter`. `NewUserService(repo, hasher, starter)` y `users.NewModule(db, hasher, starter)`, y en `main` pasar `verifyModule.Service`. Quitar el TODO de `Create`. Pruebas:
   - Un correo nuevo llama a `Start` una vez con el `userID` y el correo guardados.
   - Un correo existente y la carrera en `Save` no llaman a `Start` (C7).
   - Si `Start` falla, `Create` devuelve `nil` y el log no contiene el correo (C7).

10. **`auth`: exigir correo verificado** — Agregar `EmailVerifiedAt` a la proyección, `EmailVerified` a `Credentials`, `ErrEmailNotVerified` y la revisión en `Login`. En `adapter/in/http/errors.go`, traducir a `httpx.New(403, "email_not_verified", …)`. Pruebas:
    - Con contraseña correcta y correo sin verificar, el servicio da `ErrEmailNotVerified` y el handler `403` con código `email_not_verified`.
    - Con contraseña incorrecta y correo sin verificar, da `ErrInvalidCredentials` (401) (C8).
    - Con correo verificado, emite el token.

## 6. Criterios de aceptación

- [x] `make ci` pasa.
- [x] `make arch` pasa: `domain`, `port` y `application` de los tres módulos no importan infraestructura.
- [x] `make migrate-up` y `make migrate-reset` funcionan con la migración 00005. (job Migraciones)
- [x] De punta a punta contra Postgres y Mailpit local: registrarse, ver el correo en Mailpit (`http://localhost:8025`), confirmar con el código (`200`) e iniciar sesión (`200`). (prueba manual)
- [x] Antes de confirmar, el login con contraseña correcta responde `403 email_not_verified`; con contraseña incorrecta, `401`. (C8; pruebas de `auth` y prueba manual)
- [x] `email_verifications.code_hash` no contiene el código en claro, y el código no aparece en respuestas ni en logs del servidor. (C1, C2; pruebas y prueba manual buscando el código en los logs)
- [x] Las fallas de `confirm` responden el mismo `400` byte a byte: correo desconocido, ya verificado, código incorrecto, vencido, usado y formato inválido. (C3; prueba de handler)
- [x] Tras 5 intentos fallidos, el código correcto responde `400`. Con 20 peticiones paralelas y códigos incorrectos, `attempts` no pasa de 5. (C4; prueba de aplicación y prueba manual)
- [x] Un código vencido o ya usado responde `400`. (C5; pruebas de dominio y aplicación)
- [x] `resend` responde `202` con el mismo cuerpo para correo desconocido, verificado, en cooldown y válido. Solo el último envía un correo, y el código anterior deja de servir. (C6; pruebas y prueba manual con Mailpit)
- [x] Registrarse con un correo ya registrado no envía ningún correo y responde igual que en SPEC 01. Con Mailpit apagado, el registro sigue respondiendo `202`. (C7; pruebas y prueba manual)
- [x] El servidor no arranca sin `VERIFICATION_CODE_KEY` o con una clave de 31 bytes. (C9; prueba de config y prueba manual)
- [x] `requireTLS` falla contra un servidor sin STARTTLS, y sin `requireTLS` un host remoto da error. (C10; pruebas del adaptador)
- [x] Un destinatario con `\r\n` da error sin conectar. (C11; prueba del adaptador)
- [x] `verification` no contiene ninguna escritura a la tabla `users`, y un usuario eliminado no recibe código en `resend`. (C12; revisión del diff y prueba de `user_lookup`)
- [x] `docker compose config` muestra los puertos de Mailpit solo en `127.0.0.1`. (C13)
- [x] `Docs/producto/glosario.md` define "Código de verificación".

## 7. Decisiones

- **Sí:** núcleo (generar, enviar, confirmar, reenviar) más el bloqueo del login. Es lo mínimo para que HU-02 tenga sentido. El aviso al dueño existente y la limpieza de códigos van aparte.
- **No:** todo el issue en una spec. Sumaría un cuarto flujo de correo y un trabajo programado.
- **Sí:** SMTP con `net/smtp` más Mailpit en local. Sin dependencias, y sirve para cualquier proveedor SMTP en producción.
- **No:** SDK de SES o SendGrid. Dependencia y cuenta externa ahora, y ata a un proveedor.
- **No:** solo puerto y fake. La funcionalidad no se podría probar de punta a punta.
- **Sí:** el registro dispara el primer código en el mismo proceso, a través de un puerto de `users` que satisface `verification`. Nadie puede hacer que se envíen correos a direcciones ajenas sin registrarse con ellas.
- **No:** el cliente pide el primer código. Abre el envío de correos arbitrarios.
- **Sí:** `users` marca `email_verified_at` mediante `EmailConfirmer`. Solo el dueño escribe su tabla.
- **No:** `verification` escribe `users` directamente.
- **Sí:** `verification` lee `users` con su propia proyección read-only (`user_lookup.go`), como `auth`.
- **Sí:** `main` rompe el ciclo de construcción (users necesita a verification y viceversa) con un `EmailConfirmer` que delega en `userModule.Service`, asignado después.
- **Sí:** 6 dígitos con HMAC-SHA256 y clave propia que incluye el `userID`. Si se filtra la base, sin la clave no se puede probar el millón de códigos fuera de línea, y un código no sirve para otro usuario.
- **No:** bcrypt para el código. Agrega ~100 ms por intento sin ventaja frente al HMAC con clave.
- **No:** 8 caracteres alfanuméricos. Peores de teclear en el celular.
- **Sí:** 15 minutos, 5 intentos y 60 segundos de cooldown, como constantes de dominio.
- **No:** hacerlos configurables por variables de entorno. Nadie lo pidió todavía.
- **Sí:** si el envío falla, el registro igual responde `202`. Mantiene la respuesta uniforme de SPEC 01, y la persona usa `resend`.
- **Sí:** `403 email_not_verified` en el login, solo después de validar la contraseña. Quien lo recibe ya demostró conocer la contraseña.
- **No:** `401` genérico. La persona no sabría que debe confirmar su correo.
- **Sí:** envío asíncrono mediante un decorador en `internal/shared/email`. La aplicación sigue siendo síncrona y fácil de probar, y el tiempo de respuesta no depende del SMTP (A5).
- **Sí:** rutas `confirm` y `resend`, y se elimina `verify-email`. El nombre actual no dice qué hace.
- **Sí:** una fila por `(user_id, purpose)`, con índice único y `Upsert`. Nunca hay dos códigos vivos.
- **No:** una fila nueva por código. Más lógica para saber cuál está vigente.
- **Sí:** contar intentos con un `UPDATE` atómico, antes de comparar. Las peticiones paralelas no superan el límite.
- **Sí:** `VERIFICATION_CODE_KEY` obligatoria, de 32 bytes o más, sin valor por defecto. Evita repetir el default inseguro de `JWT_SECRET`, que queda para otra spec.
- **Sí:** STARTTLS obligatorio fuera de `development`, y texto plano solo hacia `localhost`.
- **No:** migración que marque verificados a los usuarios existentes. No hay usuarios reales; en local se usa `resend` o se borra la base.
- **Sí:** en `Confirm`, `MarkEmailVerified` va antes que `MarkUsed`. Si falla lo segundo, el usuario ya quedó verificado y el código no se puede volver a usar, porque `Confirm` falla con un correo ya verificado.
- **Sí:** el adaptador SMTP vive en `internal/shared/email`. HU-04 lo va a reutilizar.

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| `confirm` y `resend` hacen más consultas con un correo existente que con uno desconocido, así que el tiempo puede delatar el correo. | Las diferencias son de pocos milisegundos de base de datos y no hay SMTP en el camino. El limitador de peticiones (spec propia) reduce las mediciones posibles. Riesgo aceptado. |
| Sin limitador, alguien puede llamar a `resend` en bucle sobre un correo ajeno. | El cooldown de 60 segundos limita a un correo por minuto por cuenta. El limitador lo cerrará. |
| Si el proceso se reinicia, un envío asíncrono en curso se pierde. | La persona usa `resend`. Una cola persistente queda para cuando haya volumen. |
| Las bases locales con usuarios previos quedan sin poder iniciar sesión. | `resend`, o `make migrate-reset`. Se avisa en el PR. |
| `net/smtp` está congelado en la librería estándar. | Cubre STARTTLS y PLAIN, que es lo que se necesita. Si el proveedor exige otra cosa, se cambia solo el adaptador. |

## Lo que **no** está en esta spec

- Aviso al dueño de un correo ya registrado.
- Limpieza de códigos vencidos.
- Limitador de peticiones.
- Proveedor SMTP de producción y correos con HTML o marca.
- Recuperación de contraseña (HU-04).
- Corregir el default inseguro de `JWT_SECRET`.
- Migración de usuarios existentes a verificados.

Cada uno, si llega, va en su propia spec.
