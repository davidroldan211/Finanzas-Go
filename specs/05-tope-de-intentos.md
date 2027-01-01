# SPEC 05 — Tope de intentos

> **Estado:** Implementado
> **Tipo:** security
> **Depende de:** SPEC 01, SPEC 02, SPEC 03, SPEC 04
> **Historias:** —
> **Capacidades:** CAP-01, CAP-02, CAP-04
> **Fecha:** 2027-01-01
> **Objetivo:** Que la API limite los intentos repetidos en el login, el registro, los códigos y la contraseña actual para frenar la fuerza bruta y el abuso.

## 1. Por qué existe esta spec

Las specs 01 a 04 dejaron el limitador para una spec transversal. Es un requisito de SEC-3 (A4) y cubre parte de A16. No corresponde a una historia de usuario: protege las capacidades de Identidad que ya existen.

Hoy cada código admite 5 intentos y hay 60 segundos entre códigos, pero nada limita el volumen por persona ni por origen.

Introduce un paquete compartido que usan tres módulos (`auth`, `users` y `verification`). Las reglas viven juntas en un solo lugar, para que la política se lea de un vistazo.

**Término nuevo**, que se agrega al glosario en el Paso 1:

- **Tope de intentos:** cantidad máxima de veces que se puede intentar una acción durante una ventana de tiempo. Al llegar al tope hay que esperar a que termine la ventana.

## 2. Alcance

**Entra:**

- Topes en estas acciones:

| Acción | Qué cuenta | Clave | Tope | Ventana | Regla |
| --- | --- | --- | --- | --- | --- |
| `POST /login` | Contraseña incorrecta o correo desconocido | correo + IP | 5 | 15 min | `login.email_ip` |
| | | correo | 50 | 1 h | `login.email` |
| | | IP | 100 | 15 min | `login.ip` |
| `POST /users` (registro) | Todo registro con datos válidos | IP | 20 | 1 h | `register.ip` |
| `POST /users/:id/email-change` | Contraseña actual incorrecta | usuario | 5 | 15 min | `password.user` |
| | Todo pedido de código | usuario | 5 | 1 h | `code_request.account` |
| | | IP | 20 | 1 h | `code_request.ip` |
| `POST /verification/resend` | Todo pedido de código | correo | 5 | 1 h | `code_request.account` |
| | | IP | 20 | 1 h | `code_request.ip` |
| `POST /verification/confirm` | Código incorrecto | correo | 15 | 1 h | `code_confirm.account` |
| | | IP | 100 | 15 min | `code_confirm.ip` |
| `POST /users/:id/email-change/confirm` | Código incorrecto | usuario | 15 | 1 h | `code_confirm.account` |
| | | IP | 100 | 15 min | `code_confirm.ip` |

- Al llegar a cualquier tope, la API responde `429 rate_limited` con la cabecera `Retry-After` y el tiempo de espera en el mensaje.
- Entrar bien borra el contador de correo + IP. Los del correo y la IP siguen.
- Los contadores viven en Postgres, sin correos ni IPs legibles.
- Una línea de log cuando una clave llega a su tope, con el nombre de la regla y nada más.
- `RATE_LIMIT_KEY`, obligatoria.
- `TRUSTED_PROXIES`, obligatoria en producción.

**Fuera de alcance (para specs futuras):**

- Un límite general para toda la API, incluidas las rutas autenticadas (A16).
- Registro de eventos de seguridad y alertas (SEC-3).
- CAPTCHA o segundo factor.
- Listas de IPs bloqueadas o permitidas.
- Avisar al usuario de intentos fallidos contra su cuenta.
- Desbloqueo por un admin.
- Recuperar la contraseña (HU-04). Reutilizará esta pieza.

## 3. Modelo de datos

**Migración** — `db/migrations/00007_create_attempt_counters.sql` (nueva).

```sql
-- +goose Up
CREATE TABLE attempt_counters (
    key_hash   TEXT PRIMARY KEY,
    count      INT         NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_attempt_counters_expires_at ON attempt_counters (expires_at);

-- +goose Down
DROP TABLE IF EXISTS attempt_counters;
```

Hay una fila por clave. La ventana empieza con el primer intento y es fija: los rechazos no la alargan. Una fila vencida se reutiliza desde cero.

### Paquete compartido

**Tipos y reglas** — `internal/shared/attempts/` (nuevo). Solo usa la librería estándar, así que `application` puede importarlo.

```go
type Rule struct {
	Name   string
	Max    int
	Window time.Duration
}

// Key es lo que se cuenta: una regla aplicada a un sujeto.
type Key struct {
	Rule    Rule
	Subject string
}

func (r Rule) For(subject ...string) Key

// LimitError indica que una clave llegó a su tope.
type LimitError struct {
	RetryAfter time.Duration
}

// IPSubject normaliza una IP: IPv4 completa, IPv6 por su prefijo /64.
func IPSubject(ip string) string

// EmailSubject normaliza un correo: sin espacios y en minúsculas.
func EmailSubject(email string) string
```

`rules.go` declara las nueve reglas de la sección 2 como variables del paquete.

**Limitador** — `internal/shared/attempts/postgres/limiter.go`

```go
func NewLimiter(db *gorm.DB, key []byte) (*Limiter, error) // error si key < 32 bytes

// Take cuenta un intento en todas las claves o en ninguna. Si alguna ya
// está en su tope, devuelve *attempts.LimitError.
func (l *Limiter) Take(ctx context.Context, keys ...attempts.Key) error
// GiveBack devuelve un intento que resultó correcto.
func (l *Limiter) GiveBack(ctx context.Context, keys ...attempts.Key) error
// Reset borra el contador de una clave.
func (l *Limiter) Reset(ctx context.Context, key attempts.Key) error
```

- `key_hash` es `hex(HMAC-SHA256(RATE_LIMIT_KEY, regla || 0x00 || sujeto))`.
- `Take` corre en una transacción, con un `INSERT … ON CONFLICT DO UPDATE … RETURNING` por clave:
  - Recorre las claves en orden de hash, para que dos peticiones no se bloqueen entre sí.
  - Si alguna pasa de su tope, revierte todo. `RetryAfter` es la espera más larga entre las claves excedidas.
- Después de un `Take` exitoso borra hasta 100 filas vencidas, con `SKIP LOCKED`. Si eso falla, lo registra y sigue.
- Si el intento contado es justo el que llega al tope, registra una línea con el nombre de la regla.

**Puertos de salida** — cada módulo define en `port/out/attempt_limiter.go` solo lo que usa. `*postgres.Limiter` los satisface todos.

| Módulo | Métodos |
| --- | --- |
| `auth` | `Take`, `GiveBack`, `Reset` |
| `users` | `Take`, `GiveBack` |
| `verification` | `Take`, `GiveBack` |

### Casos de uso

**Regla general:** en las acciones que cuentan solo los fallos, el intento se cuenta **antes** de comprobar y se devuelve si era correcto. Así, muchas peticiones simultáneas no superan el tope.

- **`auth.Login`:**
  1. `Take` de las tres claves. Si hay tope, no consulta al usuario ni compara la contraseña.
  2. Comprueba como hoy. Con correo desconocido o contraseña incorrecta, el intento queda contado.
  3. Con la contraseña correcta, `GiveBack` del correo y de la IP, y `Reset` de correo + IP. Aplica también si después responde que el usuario está inactivo o sin verificar.
- **`users.Create`:** valida los datos, `Take` de `register.ip` y después calcula el hash.
- **`users.RequestEmailChange`:**
  1. Comprueba que el actor es el propio usuario, como hoy.
  2. `Take` de `password.user`, compara y, si es correcta, `GiveBack`.
  3. Valida el correo nuevo.
  4. `Take` de `code_request.*`, antes de consultar si el correo existe.
- **`users.ConfirmEmailChange`:** comprueba el actor, `Take` de `code_confirm.*`, valida el código y, si es correcto, `GiveBack`.
- **`verification.Resend`:** `Take` de `code_request.*` antes de buscar al usuario.
- **`verification.Confirm`:** rechaza un código mal formado como hoy, `Take` de `code_confirm.*` antes de buscar al usuario y, si el código es correcto, `GiveBack`.

La IP llega en los comandos como `ClientIP string`. La llena el handler con `c.ClientIP()`. `Resend` y `Confirm` pasan a recibir un comando con `Email`, `Code` y `ClientIP`.

Si `GiveBack` o `Reset` fallan, se registra el nombre de la regla y la acción sigue. Solo queda un intento contado de más.

### HTTP y configuración

- `internal/httpx`: `RateLimited(retryAfter time.Duration) *AppError`. `Abort` escribe `Retry-After` en segundos, redondeado hacia arriba y con un mínimo de 1.
- Cada `toAppError` traduce `*attempts.LimitError` a esa respuesta.

```json
{"error":{"code":"rate_limited","message":"Demasiados intentos. Intenta de nuevo en 12 minutos."}}
```

- El `429` de 60 segundos entre códigos (SPEC 03) no cambia.
- `config`:
  - `RATE_LIMIT_KEY`: obligatoria en todo entorno, de 32 bytes o más, sin valor por defecto.
  - `TRUSTED_PROXIES`: obligatoria con `APP_ENV=production`. El valor `none` significa que la API recibe el tráfico directo.
  - `LoadDatabaseConfig` no exige ninguna de las dos.

## 4. Impacto en seguridad

- **Datos que toca:**
  - Correo, IP e ID de usuario (Confidencial). Solo se guarda su HMAC, y por poco tiempo.
  - `RATE_LIMIT_KEY` es un secreto de la plataforma (Restringido).
- **Quién puede acceder:** nadie consulta los contadores por la API. No hay rutas nuevas.
- **Escenarios de SEC-0:**
  - A4 (fuerza bruta y contraseñas filtradas): topes por cuenta, por IP y por la pareja.
  - A5 (correos registrados): los topes cuentan igual con correos que no existen.
  - A7 (secretos): clave obligatoria y fuera del repositorio.
  - A13 (sesión ajena): tope a la contraseña actual.
  - A16 (abuso): tope a los registros y a los correos enviados.
- **Controles:**
  - C1. Cada acción de la tabla responde `429` al pasar su tope, sin ejecutar la acción: no compara contraseñas, no crea usuarios y no envía correos.
  - C2. Peticiones simultáneas no superan el tope.
  - C3. El tope y su respuesta son idénticos para un correo registrado y uno desconocido.
  - C4. Un atacante desde una IP llega al tope de correo + IP sin afectar al dueño desde otra IP.
  - C5. Entrar bien borra solo el contador de correo + IP.
  - C6. La tabla no contiene correos, IPs ni IDs legibles. Sin `RATE_LIMIT_KEY` no se pueden deducir.
  - C7. Los logs llevan el nombre de la regla, nunca el correo, la IP ni el hash.
  - C8. Si no se puede contar, la acción no se ejecuta y responde `500`.
  - C9. El servidor no arranca sin `RATE_LIMIT_KEY` válida. En producción tampoco sin `TRUSTED_PROXIES`.
  - C10. La IP sale de `c.ClientIP()`. Una cabecera `X-Forwarded-For` enviada por un cliente que no es un proxy de confianza se ignora.
- **Datos nuevos que se piden:** ninguno. La IP ya llega con cada petición, y no se guarda en claro.
- **Dependencias nuevas:** ninguna.

## 5. Plan de implementación

1. **Glosario y migración** — Agregar "Tope de intentos" al glosario y crear la 00007 con `make migrate-create name=create_attempt_counters`. Verificación: `up`, `down` y `up` contra Postgres.

2. **Tipos y reglas** — Crear `internal/shared/attempts/`. Pruebas:
   - Las nueve reglas tienen el tope y la ventana de la sección 2.
   - `IPSubject` deja igual una IPv4, agrupa dos IPv6 del mismo `/64` y separa dos de distinto `/64`. Una IPv4 escrita como IPv6 cuenta como IPv4.
   - `EmailSubject` ignora mayúsculas y espacios.

3. **Limitador en Postgres** — Crear `internal/shared/attempts/postgres/`. Ampliar `make arch` para que `domain`, `port` y `application` no importen ese paquete. Pruebas con una base falsa:
   - Una clave de 31 bytes da error (C9).
   - El hash cambia con la regla, el sujeto y la clave, y no contiene el sujeto (C6).
   - Las claves se recorren en orden, y una excedida revierte la transacción.
   - La línea de log aparece solo al llegar al tope y no contiene el sujeto ni el hash (C7).

4. **Respuesta `429`** — Agregar `RateLimited` a `httpx`. Pruebas: cabecera en segundos hacia arriba, mínimo 1, y mensaje en singular y plural.

5. **Configuración** — Agregar `RATE_LIMIT_KEY` y la validación de `TRUSTED_PROXIES`, y documentarlas en `.env.template`. Pruebas (C9):
   - Sin clave o con 31 bytes, error.
   - En producción sin `TRUSTED_PROXIES`, error; con `none`, lista vacía. En desarrollo no se exige.
   - `LoadDatabaseConfig` funciona sin ninguna de las dos.

6. **`auth`: login** — Agregar el puerto, `ClientIP` en `LoginCommand` y los pasos de la sección 3. Construir el limitador en `main`. Pruebas:
   - Con tope, no llama a `FindByEmail` ni a `Matches` (C1).
   - Correo desconocido y contraseña incorrecta hacen las mismas llamadas al limitador (C3).
   - Con contraseña correcta devuelve correo e IP y borra solo correo + IP (C5).
   - Si `Take` falla, propaga el error y no comprueba nada (C8).
   - El handler responde `429` con `Retry-After`.

7. **`users`: registro, contraseña y códigos** — Agregar el puerto, `ClientIP` en los comandos y los topes de `Create`, `RequestEmailChange` y `ConfirmEmailChange`. Pruebas:
   - Con tope en el registro no calcula el hash ni guarda (C1). Un registro con datos inválidos no cuenta.
   - Una contraseña actual incorrecta queda contada, y una correcta se devuelve.
   - El pedido de código se cuenta antes de consultar si el correo existe (C3).
   - Con tope no se gasta el código ni se envía correo (C1).

8. **`verification`: códigos** — Agregar el puerto, los comandos y los topes de `Resend` y `Confirm`. Pruebas:
   - Con tope no busca al usuario ni envía (C1).
   - Correo desconocido, verificado y en espera cuentan igual (C3).
   - Un código correcto devuelve el intento. Uno mal formado no cuenta.

9. **Documentación** — Actualizar `CLAUDE.md`: el paquete, las variables obligatorias y cómo agregar una regla.

## 6. Criterios de aceptación

- [x] `make ci` pasa.
- [x] `make arch` pasa, y ningún `application` importa `internal/shared/attempts/postgres`.
- [x] `make migrate-up` y `make migrate-reset` funcionan con la migración 00007. (job Migraciones)
- [x] Login: tras 5 fallos con el mismo correo e IP, el sexto intento responde `429`, aunque la contraseña sea correcta. Al terminar la ventana, vuelve a entrar. (C1; prueba manual ajustando `expires_at`)
- [x] Los demás topes de la tabla responden `429` en el intento siguiente a su máximo, y la acción no se ejecuta. (C1; pruebas de aplicación y prueba manual)
- [x] Con 50 logins fallidos simultáneos del mismo correo e IP, exactamente 5 responden `401` y 45 responden `429`. (C2; prueba manual)
- [x] La secuencia de respuestas de un correo desconocido es idéntica a la de uno registrado, en login, `resend` y `confirm`. (C3; pruebas de aplicación y prueba manual)
- [x] Con el tope de correo + IP alcanzado desde una IP, el dueño entra desde otra. (C4; prueba manual)
- [x] Tras 4 fallos y un ingreso correcto, otros 4 fallos no llegan al tope. Los contadores del correo y de la IP conservan los 8. (C5; prueba de aplicación y prueba manual)
- [x] `attempt_counters` no contiene correos, IPs ni IDs en claro. (C6; prueba y prueba manual)
- [x] Al llegar a un tope aparece una línea de log con la regla, y ningún log contiene el correo, la IP ni el hash. (C7; pruebas y búsqueda en los logs). El log de acceso de Gin queda fuera de este criterio.
- [x] Si el limitador falla, login, registro y códigos responden `500` sin ejecutar la acción. (C8; pruebas de aplicación)
- [x] El servidor no arranca sin `RATE_LIMIT_KEY`, con una de 31 bytes, ni en producción sin `TRUSTED_PROXIES`. (C9; pruebas de configuración y prueba manual)
- [x] Cambiar `X-Forwarded-For` en cada petición no evita el tope por IP cuando no hay proxies de confianza. (C10; prueba manual)
- [x] Todo `429` del limitador trae `Retry-After`, y el valor coincide con la ventana restante. (prueba de `httpx` y prueba manual)
- [x] Las filas vencidas se borran al contar intentos nuevos. (prueba manual)
- [x] El glosario define "Tope de intentos".

## 7. Decisiones

**Confirmadas por la persona (2027-01-01):**

- **Sí:** contadores en Postgres. Sobreviven a reinicios y sirven con varias instancias.
- **No:** en memoria del proceso. Se pierden al desplegar, y el límite se multiplica por cada instancia.
- **No:** Redis. Otro servicio que operar para un MVP sin tráfico.
- **Sí:** contar por IP y por cuenta. Una sola de las dos deja un ataque sin freno.
- **Sí:** tope bajo por correo + IP y alto por correo. Quien ataca se bloquea a sí mismo, no al dueño.
- **No:** un solo tope por cuenta. Cualquiera podría dejar a otro sin entrar.
- **Sí:** contar solo los fallos en login y contraseña actual. Varios usuarios en la misma red no se bloquean por entrar bien.
- **Sí:** contar siempre el registro y los pedidos de código. Su abuso es el volumen.
- **Sí:** topes equilibrados. En Colombia muchos usuarios de datos móviles comparten IP.
- **Sí:** `429` con el tiempo de espera. El usuario legítimo sabe cuándo volver.
- **Sí:** HMAC con una clave propia. Una filtración de la tabla no revela quién intenta entrar.
- **No:** reutilizar `VERIFICATION_CODE_KEY`. Un secreto, un uso.
- **Sí:** entrar bien borra solo correo + IP. Borrarlos todos le regalaría intentos a quien ataca.
- **Sí:** `TRUSTED_PROXIES` obligatoria en producción. Sin ella, todos los usuarios compartirían la IP del proxy.
- **Sí:** limpieza de a poco, al escribir. Sin trabajos programados.
- **Sí:** una línea de log al llegar al tope, sin datos personales.

**Técnicas, propuestas en esta spec (revisar al aprobar):**

- **Sí:** contar antes y devolver después. Contar solo al fallar dejaría pasar una ráfaga de peticiones simultáneas.
- **Sí:** con el tope alcanzado se rechaza también la contraseña correcta. Comprobarla le confirmaría al atacante que acertó.
- **Sí:** ventana fija desde el primer intento, que los rechazos no alargan. Es simple y el usuario siempre sabe cuándo termina.
- **Sí:** si el limitador falla, responde `500`. Usa la misma base que la acción, así que dejar pasar no ayudaría a nadie.
- **Sí:** los topes se aplican en `application`, no en un middleware. Solo ahí se sabe si el intento falló y de qué usuario es.
- **Sí:** las reglas en un solo archivo compartido. El registro y el cambio de correo comparten así el tope de códigos por IP.
- **Sí:** agrupar IPv6 por `/64`. Un solo cliente suele tener uno entero, y podría usar una dirección distinta en cada intento.
- **Sí:** una contraseña correcta de un usuario inactivo o sin verificar no cuenta como fallo. Quien la envía ya demostró conocerla.

**Agregada durante la implementación (2027-01-01):**

- **Sí:** ampliar `internal/shared/db/gorm_logger.go` para que tampoco registre valores en las consultas que terminan en `Scan`. GORM las registra con otro logger, y una consulta lenta del limitador dejaba el hash en el log. La prueba de punta a punta lo detectó (C7).

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| Un ataque desde muchas IPs puede alcanzar los 50 fallos por hora de un correo y dejar afuera a su dueño. | Dura como máximo una hora, y las sesiones abiertas siguen sirviendo. El aviso al usuario y el segundo factor van en otras specs. |
| Muchos usuarios detrás de la misma IP pueden llegar juntos a un tope. | Los topes por IP son altos y los ingresos correctos no cuentan. Se ajustan con datos reales en la beta (F6). |
| La línea de log puede aparecer cuando el último intento permitido resulta correcto. | Es un aviso para notar ataques, no una prueba. Ocurre rara vez. |
| Cada petición limitada escribe en la base. | Son pocas rutas, y en login y registro el costo dominante sigue siendo bcrypt. |
| Un `.env` sin `RATE_LIMIT_KEY` deja de arrancar. | Se avisa en el PR, con el comando para generarla. |
| Las pruebas manuales en local pueden llegar a los topes. | Borrar las filas de `attempt_counters` los reinicia. |

## Lo que **no** está en esta spec

- Límite general para toda la API.
- Registro de eventos de seguridad y alertas.
- CAPTCHA y segundo factor.
- Listas de IPs.
- Aviso al usuario de intentos fallidos.
- Desbloqueo por un admin.
- Recuperación de contraseña.

Cada uno, si llega, va en su propia spec.
