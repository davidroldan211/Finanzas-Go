# SPEC 04 — Sesiones que se pueden cerrar

> **Estado:** Implementado
> **Tipo:** feat
> **Depende de:** SPEC 01, SPEC 02, SPEC 03
> **Historias:** HU-03
> **Capacidades:** CAP-02
> **Fecha:** 2027-01-01
> **Objetivo:** Que un usuario pueda cerrar su sesión en un dispositivo o en todos, y que una sesión cerrada, vencida o de un usuario inactivo deje de servir de inmediato.

## 1. Por qué existe esta spec

Iniciar sesión ya existe: `POST /api/v1/login` entrega un token firmado que vale por sí solo hasta que vence. Ese diseño no tiene forma de cerrar una sesión antes de tiempo.

Esta spec reemplaza el token firmado por sesiones guardadas en la base. Con eso:

- El usuario cierra la sesión actual o todas las suyas.
- El estado y el rol del usuario se leen en cada petición, no en el momento de entrar.
- Cambiar el correo cierra las demás sesiones, lo que SPEC 03 dejó para otra spec.
- Desaparece la clave de firma de tokens, que era un secreto más por proteger (A6).

Rompe un patrón del proyecto: `auth` deja de ser de solo lectura y pasa a tener su propia tabla.

**Término nuevo**, que se agrega al glosario en el Paso 1:

- **Sesión:** acceso abierto de un usuario en un dispositivo. Empieza cuando entra y termina cuando la cierra o vence. Un usuario puede tener varias a la vez.

## 2. Alcance

**Entra:**

- `POST /api/v1/login` crea una sesión. La petición y la forma de la respuesta no cambian.
- `POST /api/v1/logout` cierra la sesión actual.
- `POST /api/v1/logout/all` cierra todas las sesiones del usuario, incluida la actual.
- Una sesión vence tras 7 días sin uso, y como máximo 30 días después de haber entrado.
- El guard comprueba en cada petición que la sesión exista y esté vigente, y que el usuario siga activo. Usa el rol actual del usuario.
- Confirmar un cambio de correo cierra las demás sesiones y conserva la actual.
- Desactivar o eliminar a un usuario cierra todas sus sesiones.
- Se eliminan el token firmado, `JWT_SECRET` y `JWT_EXPIRES_IN`.

**Fuera de alcance (para specs futuras):**

- Ver la lista de sesiones abiertas o cerrar una en particular.
- Guardar el dispositivo, el navegador o la IP de cada sesión.
- Que un admin cierre las sesiones de otro usuario sin desactivarlo.
- Cerrar sesiones al recuperar o cambiar la contraseña (HU-04). Reutilizará los puertos de esta spec.
- Un máximo de sesiones por usuario.
- Un trabajo programado que borre las sesiones vencidas.
- Dónde guarda el cliente el token, y si va en una cookie (F5, SEC-5).
- Limitador de peticiones al login (A4, A16).
- Registro de eventos de seguridad (SEC-3).

## 3. Modelo de datos

**Migración** — `db/migrations/00006_create_sessions.sql` (nueva).

```sql
-- +goose Up
CREATE TABLE sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   TEXT        NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_sessions_user_id ON sessions (user_id);

-- +goose Down
DROP TABLE IF EXISTS sessions;
```

Una sesión cerrada se borra; no hay columna `revoked_at`.

### `auth`

**Dominio** — `internal/auth/domain/session.go` (nuevo)

```go
const (
	SessionIdleTTL       = 7 * 24 * time.Hour  // sin uso
	SessionMaxTTL        = 30 * 24 * time.Hour // desde que entró
	SessionTouchInterval = time.Hour           // mínimo entre dos registros de uso
)

type Session struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	TokenHash  string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
}

func NewSession(userID uuid.UUID, tokenHash string, now time.Time) *Session
func (s *Session) IsValid(now time.Time) bool    // now < ExpiresAt y now < LastUsedAt + SessionIdleTTL
func (s *Session) NeedsTouch(now time.Time) bool // now >= LastUsedAt + SessionTouchInterval

// SessionOwner es el estado actual del dueño, leído junto con la sesión.
type SessionOwner struct {
	Role   string
	Active bool // is_active y no eliminado
}

// Identity es quien hace la petición, ya autenticado.
type Identity struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Role      string
}
```

- `Credentials.UserID` pasa de `string` a `uuid.UUID`.
- Se eliminan `Claims` y `Token`.
- `ErrInvalidToken` cubre un token desconocido, de una sesión cerrada o vencida, y de un usuario inactivo o eliminado.
- `ErrSessionNotFound` es un sentinel interno del repositorio.

**Puerto de entrada** — `internal/auth/port/in/auth_service.go`

```go
type AuthService interface {
	// Login devuelve el token en claro. Es la única vez que existe fuera
	// del cliente.
	Login(ctx context.Context, cmd LoginCommand) (string, error)
	// Authenticate lo usa el guard. Devuelve ErrInvalidToken ante cualquier
	// token que no sirva, y otro error si la base falla.
	Authenticate(ctx context.Context, token string) (domain.Identity, error)
	Logout(ctx context.Context, actor domain.Identity) error
	LogoutAll(ctx context.Context, actor domain.Identity) error
	// RevokeAll y RevokeOthers no tienen ruta HTTP: los consume users.
	RevokeAll(ctx context.Context, userID uuid.UUID) error
	RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error
}
```

**Puertos de salida** — `internal/auth/port/out/`

```go
type SessionRepository interface {
	Create(ctx context.Context, s *domain.Session) error
	// FindByTokenHash lee la sesión y el estado actual de su dueño en una
	// sola consulta. Devuelve ErrSessionNotFound si no existe.
	FindByTokenHash(ctx context.Context, hash string) (*domain.Session, domain.SessionOwner, error)
	// Touch actualiza last_used_at. Nunca crea una fila.
	Touch(ctx context.Context, id uuid.UUID, at time.Time) error
	Delete(ctx context.Context, id uuid.UUID) error
	DeleteAll(ctx context.Context, userID uuid.UUID) error
	DeleteOthers(ctx context.Context, userID, keepID uuid.UUID) error
	// DeleteExpired borra las sesiones vencidas de un usuario, por
	// inactividad o por duración máxima.
	DeleteExpired(ctx context.Context, userID uuid.UUID, now time.Time) error
}

type SessionTokens interface {
	Generate() (string, error) // 32 bytes de crypto/rand en base64url
	Hash(token string) string  // hex(SHA-256(token))
}
```

- Borrar una sesión que ya no existe no es un error.
- Se elimina `TokenProvider`.

**Adaptadores**

- `internal/auth/adapter/out/postgres/session_repository.go`: modelo propio de `sessions`. `FindByTokenHash` hace `JOIN` con `users` en solo lectura (`role`, `is_active`, `deleted_at`). `auth` sigue sin escribir en `users`.
- `internal/shared/security/session_tokens.go`: implementa `SessionTokens`. Se eliminan `hmac_token_provider.go` y sus pruebas.
- `internal/auth/adapter/in/http/auth_guard.go`: `NewGuard` recibe un `Authenticate` en vez de `TokenProvider`. Deja en el contexto `CtxUserID`, `CtxUserRole` y `CtxSessionID`, que es nueva en `internal/httpx/gin.go`.

**Orden de `Login`:**

1. Contraseña, usuario activo y correo verificado, como hoy.
2. `DeleteExpired` del usuario.
3. `Generate` y `Create` con el hash.

**Orden de `Authenticate`:**

1. `FindByTokenHash(Hash(token))`.
2. El dueño está activo y la sesión es válida. Si no, `ErrInvalidToken`.
3. Si `NeedsTouch`, `Touch`. Si falla, se registra en el log solo el ID de la sesión y la petición sigue.

### `users`

- `Actor` agrega `SessionID uuid.UUID`. `actorFrom` lo lee del contexto y responde `401` si falta.
- `port/out/session_revoker.go`, que `auth.Service` satisface tal cual:

```go
type SessionRevoker interface {
	RevokeAll(ctx context.Context, userID uuid.UUID) error
	RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error
}
```

- `ConfirmEmailChange`: después de validar el código y antes de `ChangeEmail`, llama a `RevokeOthers` con la sesión actual. Si falla, devuelve el error y el correo no cambia.
- `Update` con `IsActive = false`: guarda y después llama a `RevokeAll`, aunque el usuario ya estuviera inactivo.
- `Delete`: llama a `RevokeAll` y después elimina.
- En `Update` y `Delete`, si cerrar las sesiones falla, devuelve el error y el admin puede repetir la petición.

### Configuración

- Se eliminan `JWTConfig`, `JWT_SECRET` y `JWT_EXPIRES_IN` de `config/env.config.go`, `.env.template` y el job Migraciones de `.github/workflows/ci.yml`.
- No hay variables nuevas. Un `.env` que todavía las tenga sigue funcionando; se ignoran.

### Contrato HTTP

| Ruta | Cuerpo | Éxito | Falla |
| --- | --- | --- | --- |
| `POST /api/v1/login` | igual que hoy | `200 {"token":"…"}` | igual que hoy |
| `POST /api/v1/logout` | ninguno | `204` | `401` |
| `POST /api/v1/logout/all` | ninguno | `204` | `401` |
| Cualquier ruta protegida | — | — | `401` si el token no sirve, `403` si el rol no alcanza, `500` si la base falla |

Todos los `401` del guard tienen el mismo cuerpo, sin decir si la sesión venció, se cerró o nunca existió.

## 4. Impacto en seguridad

- **Datos que toca:**
  - El token de sesión es una credencial (Restringido, SEC-0 §1).
  - Las fechas de uso de una sesión son Confidenciales. No se guardan IP, dispositivo ni navegador.
- **Quién puede acceder:**
  - Cada usuario cierra solo sus sesiones. Las rutas no reciben ningún ID: el usuario y la sesión salen del token.
  - `RevokeAll` y `RevokeOthers` no tienen ruta HTTP.
- **Escenarios de SEC-0:**
  - A3 (rol indebido): el rol se lee de la base en cada petición.
  - A6 (clave de firma): ya no existe.
  - A7 (secretos): el token nunca llega a los logs ni a la base en claro.
  - A13 (sesión abierta o robada): cierre inmediato, vencimiento por inactividad y duración máxima.
  - A14 (información interna): una falla de la base responde un `500` genérico.
- **Controles:**
  - C1. El token son 32 bytes de `crypto/rand`. La base guarda solo su SHA-256, y el token en claro aparece únicamente en la respuesta del login.
  - C2. `logout` cierra solo la sesión del token presentado; `logout/all`, todas las de ese usuario y ninguna de otro.
  - C3. Un token cerrado deja de servir en la petición siguiente.
  - C4. Una sesión vence a los 7 días sin uso y a los 30 días de creada, aunque se use a diario.
  - C5. Un usuario inactivo o eliminado recibe `401` en toda ruta protegida, y sus sesiones no reviven al reactivarlo.
  - C6. El guard autoriza con el rol actual del usuario, no con el que tenía al entrar.
  - C7. Confirmar un cambio de correo cierra las demás sesiones antes de cambiarlo. Si no se pueden cerrar, el correo no cambia.
  - C8. El guard falla cerrado: si la base no responde, devuelve `500` y nunca deja pasar la petición.
  - C9. Todos los `401` del guard son idénticos byte a byte.
  - C10. Ningún log contiene el token ni su hash.
- **Datos nuevos que se piden:** ninguno.
- **Dependencias nuevas:** ninguna.

## 5. Plan de implementación

1. **Glosario y migración** — Agregar "Sesión" a `Docs/producto/glosario.md` y crear la 00006 con `make migrate-create name=create_sessions`. Verificación: `make migrate-up`, `make migrate-down` y `make migrate-up` contra Postgres.

2. **Dominio de `auth`** — Agregar `session.go` y `ErrSessionNotFound`. Pruebas, con el instante exacto de cada límite:
   - `IsValid` es falso a los 7 días sin uso y a los 30 días de creada, aunque se haya usado hace un minuto (C4).
   - `NeedsTouch` es falso a los 59 minutos y verdadero a los 60.

3. **Generador de tokens** — `internal/shared/security/session_tokens.go`. Pruebas (C1):
   - El token decodifica a 32 bytes, y 1.000 tokens son distintos.
   - `Hash` es determinista, distinto del token y distinto para otro token.

4. **Repositorio de sesiones** — Definir `SessionRepository` y `SessionTokens`, e implementar `session_repository.go`. Pruebas del SQL con una conexión falsa:
   - `Touch` es un `UPDATE` que nunca inserta.
   - `DeleteAll` y `DeleteOthers` filtran por `user_id`, y el segundo excluye la sesión que se conserva (C2).
   - `ErrRecordNotFound` se traduce a `ErrSessionNotFound`.

5. **Aplicación de `auth`** — Implementar `Authenticate`, `Logout`, `LogoutAll`, `RevokeAll` y `RevokeOthers`, con los puertos nuevos en `NewAuthService`. `Login` todavía emite el token firmado. Pruebas:
   - Sesión inexistente, vencida por cada límite, y dueño inactivo o eliminado dan `ErrInvalidToken` (C3, C4, C5).
   - `Identity.Role` es el rol leído de la base (C6).
   - Un error de la base se propaga y no es `ErrInvalidToken` (C8).
   - `Touch` se llama solo si pasó una hora. Si falla, la petición sigue y el log no contiene el token ni el hash (C10).

6. **Cambiar el login y el guard** — En un solo paso, para que nunca convivan dos tipos de token:
   - `Login` crea la sesión y el guard usa `Authenticate`.
   - `NewModule` y `main` conectan el repositorio y `SessionTokens`.
   - Se eliminan `TokenProvider`, `Claims`, `Token` y `HMACTokenProvider`.

   Pruebas:
   - `Login` guarda el hash, devuelve el token y borra antes las vencidas. Con cualquier rechazo no crea ninguna sesión (C1).
   - El guard deja usuario, rol y sesión en el contexto.
   - Sin cabecera, con un token desconocido y con uno vencido, el `401` es idéntico (C9).
   - Con un error de la base, el guard responde `500` y no llama al handler (C8).

7. **Rutas de cierre** — Agregar `Logout` y `LogoutAll` al handler, con el guard del propio módulo. Pruebas (C2):
   - Ambas responden `204` sin cuerpo, y `401` sin sesión.
   - Pasan la identidad del contexto al servicio e ignoran cualquier ID del cuerpo.

8. **`users`: cerrar sesiones** — Agregar `SessionID` a `Actor`, el puerto `SessionRevoker` y sus tres usos. En `main`, `auth` se construye antes que `users`. Pruebas:
   - El orden de `ConfirmEmailChange` es validar el código, cerrar las demás y cambiar el correo. Si cerrar falla, no llama a `ChangeEmail` ni envía el aviso (C7).
   - Con un código inválido no se cierra ninguna sesión.
   - Desactivar y eliminar llaman a `RevokeAll`. Cambiar el nombre, el rol o activar no lo llaman (C5).
   - Sin sesión en el contexto, las rutas de `users` responden `401`.

9. **Configuración y documentación** — Quitar las variables `JWT_*` de la configuración, `.env.template` y el CI. Actualizar `CLAUDE.md`: el guard, las sesiones y las piezas eliminadas. Pruebas: `LoadConfig` funciona sin `JWT_*` y las ignora si están.

## 6. Criterios de aceptación

- [x] `make ci` pasa.
- [x] `make arch` pasa, y `auth` y `users` no se importan entre sí.
- [x] `make migrate-up` y `make migrate-reset` funcionan con la migración 00006. (job Migraciones)
- [x] De punta a punta contra Postgres: entrar en dos dispositivos, cerrar sesión en uno y comprobar que ese token da `401` y el otro sigue dando `200`. (C2, C3; prueba manual)
- [x] `logout/all` deja en `401` todos los tokens del usuario, y los de otro usuario siguen sirviendo. (C2; prueba de repositorio y prueba manual)
- [x] `sessions.token_hash` no contiene el token, y el token solo aparece en la respuesta del login. (C1; pruebas y prueba manual)
- [x] Una sesión con 7 días sin uso y una con 30 días de creada dan `401`. (C4; pruebas de dominio y prueba manual ajustando las fechas)
- [x] Usar una sesión dos veces en menos de una hora no cambia `last_used_at`. (prueba de aplicación)
- [x] Un usuario desactivado o eliminado recibe `401` en la petición siguiente. Al reactivarlo, sus tokens anteriores siguen en `401`. (C5; pruebas y prueba manual)
- [x] Un admin que pierde el rol recibe `403` en una ruta de admin con el mismo token. (C6; prueba de aplicación y prueba manual)
- [x] Confirmar un cambio de correo deja en `200` la sesión actual y en `401` las demás. (C7; prueba de aplicación y prueba manual)
- [x] Si cerrar las demás sesiones falla, el correo no cambia y responde `500`. (C7; prueba de aplicación)
- [x] Con la base caída, una ruta protegida responde `500` genérico y no ejecuta el handler. (C8; prueba del guard y prueba manual)
- [x] Los `401` del guard sin token, con token desconocido, cerrado y vencido son idénticos byte a byte. (C9; prueba del guard y prueba manual)
- [x] Ningún log contiene un token ni su hash. (C10; pruebas y búsqueda en los logs de la prueba manual)
- [x] El servidor arranca sin `JWT_SECRET` ni `JWT_EXPIRES_IN`, y el código no los menciona. (prueba de configuración y búsqueda)
- [x] El glosario define "Sesión".

## 7. Decisiones

**Confirmadas por la persona (2027-01-01):**

- **Sí:** tabla de sesiones, consultada en cada petición protegida. Permite cerrar un solo dispositivo y surte efecto de inmediato.
- **No:** un número de versión por usuario. Consulta la base igual y no puede cerrar un solo dispositivo.
- **No:** token corto con renovación. El cierre tardaría en surtir efecto y el cliente sería más complejo.
- **Sí:** cerrar la actual y cerrar todas. La segunda sirve cuando quedó una sesión abierta en otro equipo.
- **No:** lista de sesiones. Exige guardar datos del dispositivo, y SEC-0 pide minimizarlos.
- **Sí:** leer el estado y el rol actuales en cada petición, y cerrar las demás sesiones al cambiar el correo.
- **Sí:** 7 días sin uso y 30 días como máximo. Entrar todos los días choca con "registrar es rápido".
- **No:** 24 horas fijas, ni 30 minutos sin uso. Demasiada fricción para anotar gastos a diario.
- **Sí:** token aleatorio guardado como hash. Sin clave de firma que proteger.
- **No:** conservar el token firmado con un ID de sesión. Mantendría un secreto que ya no aporta nada.
- **Sí:** `/logout` y `/logout/all`, que hacen juego con `/login`.
- **Sí:** cerrar las demás sesiones antes de cambiar el correo. Nunca queda un correo nuevo con sesiones viejas abiertas.
- **Sí:** registrar el uso como máximo una vez por hora. Evita una escritura por petición.
- **Sí:** desactivar o eliminar cierra las sesiones para siempre. Reactivar no revive una sesión sospechosa.
- **Sí:** borrar las filas al cerrar, y las vencidas al volver a entrar. Sin historial de uso ni trabajos programados.
- **Sí:** duraciones como constantes de dominio. Son reglas de producto, como las de SPEC 02.
- **Sí:** cambiar el rol no cierra sesiones. El rol nuevo ya aplica en la petición siguiente.

**Técnicas, propuestas en esta spec (revisar al aprobar):**

- **Sí:** SHA-256 sin sal ni clave para el token. Con 32 bytes aleatorios no se puede adivinar por fuerza bruta, a diferencia de un código de 6 dígitos.
- **Sí:** las sesiones viven en `auth`. `users` las cierra a través de un puerto, y `auth` lee `users` en solo lectura.
- **Sí:** al desactivar, guardar primero y cerrar después. Así, nadie entra entre los dos pasos.
- **Sí:** al eliminar, cerrar primero. Si falla, el usuario sigue existiendo y la petición se puede repetir.
- **Sí:** si registrar el uso falla, la petición sigue. Perder un registro solo acorta la sesión.
- **Sí:** una falla de la base en el guard es `500`, no `401`. El cliente no debe borrar una sesión que todavía sirve.
- **Sí:** login y guard cambian en el mismo paso. Los tokens emitidos antes dejan de servir y cada usuario entra de nuevo.

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| Cada petición protegida hace una consulta más. | Es una búsqueda por índice único. Si llega a pesar, se evalúa una caché con su propia spec. |
| Al desplegar, todas las sesiones abiertas se cierran. | No hay usuarios reales. Se avisa en el PR. |
| Un login que empezó antes de una desactivación puede crear su sesión justo después. | El guard la rechaza mientras el usuario esté inactivo. Solo serviría si lo reactivan antes de que venza. |
| Si otro usuario ocupa el correo justo antes de confirmarlo, las demás sesiones se cierran sin que el correo cambie. | Solo hay que volver a entrar. Es el lado seguro. |
| Quien conozca la contraseña puede volver a entrar después de un cierre. | Cerrar sesiones no reemplaza cambiar la contraseña. Llega con HU-04. |
| Las sesiones vencidas de quien no vuelve a entrar quedan en la tabla. | No sirven para autenticarse. Una limpieza programada queda para cuando haya volumen. |

## Lo que **no** está en esta spec

- Lista de sesiones y datos del dispositivo.
- Cierre de sesiones de otro usuario por un admin.
- Cierre al recuperar o cambiar la contraseña.
- Máximo de sesiones por usuario.
- Limpieza programada.
- Almacenamiento del token en el cliente y cookies.
- Limitador de peticiones y registro de eventos de seguridad.

Cada uno, si llega, va en su propia spec.
