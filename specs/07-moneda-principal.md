# SPEC 07 — Elegir la moneda principal

> **Estado:** Implementado
> **Tipo:** feat
> **Depende de:** SPEC 01, SPEC 03, SPEC 04
> **Historias:** HU-20
> **Capacidades:** CAP-04 (solo moneda principal)
> **Fecha:** 2027-01-01
> **Objetivo:** Que un usuario elija entre COP, USD y EUR la moneda en la que verá sus totales.

## 1. Por qué existe esta spec

El patrimonio y el resumen mensual se muestran en la moneda principal del usuario. Hoy la app no sabe cuál es. Esta spec la guarda y define el tipo Moneda, que después usarán las cuentas y los movimientos.

Todavía no hay montos guardados, así que elegir la moneda no cambia ningún número. El efecto visible llega con HU-13 y HU-14.

## 2. Alcance

**Entra:**

- Todo usuario tiene una moneda principal. Empieza en COP, también para los usuarios que ya existen.
- `GET /api/v1/users/:id/preferences` la devuelve. La ven el propio usuario y un admin.
- `PUT /api/v1/users/:id/preferences` con `{main_currency}` la cambia. Solo el propio usuario.
- El tipo Moneda en un paquete compartido, con COP, USD y EUR.

**Fuera de alcance (para specs futuras):**

- Elegir la moneda al registrarse.
- Zona horaria y otras preferencias (resto de CAP-04).
- Decimales, redondeo y el tipo Monto. Los decide la spec de Cuentas.
- Tasas de cambio y conversión (HU-24, HU-13).
- Otras monedas.
- Una ruta que liste las monedas admitidas.

## 3. Modelo de datos

### Migración — `db/migrations/00008_add_main_currency_to_users.sql`

```sql
-- +goose Up
ALTER TABLE users
    ADD COLUMN main_currency VARCHAR(3) NOT NULL DEFAULT 'COP'
    CONSTRAINT ck_users_main_currency CHECK (main_currency ~ '^[A-Z]{3}$');

-- +goose Down
ALTER TABLE users DROP COLUMN IF EXISTS main_currency;
```

La base comprueba solo la forma del código. La lista de monedas vive en el código Go, para que agregar una no exija una migración.

### Compartido — `internal/shared/money/currency.go`

```go
// Currency es una moneda admitida, por su código ISO 4217.
type Currency string

const (
	COP Currency = "COP"
	USD Currency = "USD"
	EUR Currency = "EUR"

	// DefaultCurrency es la moneda principal de un usuario nuevo.
	DefaultCurrency = COP
)

var ErrUnsupportedCurrency = errors.New("unsupported currency")

// ParseCurrency acepta mayúsculas o minúsculas y espacios alrededor.
// Devuelve ErrUnsupportedCurrency si el código no está en la lista.
func ParseCurrency(raw string) (Currency, error)
```

El paquete usa solo la librería estándar. `domain` y `application` pueden importarlo, como ya hacen con `internal/shared/attempts`.

### `users`

**Dominio** — `internal/users/domain/`

- `User` agrega `MainCurrency money.Currency`. `NewUser` la deja en `money.DefaultCurrency`.
- `Preferences{MainCurrency money.Currency}` es lo que devuelven los casos de uso.
- `ParseMainCurrency(raw string) (money.Currency, error)` devuelve `ValidationError` en `main_currency`:
  - vacía: `"la moneda principal es obligatoria"`;
  - no admitida: `"moneda no admitida; usa COP, USD o EUR"`.
- `ErrNotOwner` es un sentinel nuevo: el actor puede ver el recurso, pero solo su dueño puede cambiarlo.

**Puerto de entrada** — `internal/users/port/in/user_service.go`

```go
GetPreferences(ctx context.Context, actor Actor, userID uuid.UUID) (domain.Preferences, error)
UpdatePreferences(ctx context.Context, actor Actor, cmd UpdatePreferencesCommand) (domain.Preferences, error)

type UpdatePreferencesCommand struct {
	UserID       uuid.UUID
	MainCurrency string
}
```

**Puerto de salida** — `UserRepository` agrega:

```go
// SetMainCurrency escribe solo la moneda principal de un usuario no
// eliminado; si no hay ninguno, ErrUserNotFound.
SetMainCurrency(ctx context.Context, id uuid.UUID, currency money.Currency) error
```

`UserRepository.Update` no escribe `main_currency`, igual que `email`, `email_verified_at` y `password`. `SetMainCurrency` es la única escritura de la moneda de un usuario existente.

**Orden de `UpdatePreferences`:**

1. Si `UserID` es nulo, `ErrInvalidUserID`.
2. Si el actor no puede ver al usuario (`CanAccess`), `ErrUserNotFound`.
3. Si el actor no es el propio usuario (`IsSelf`), `ErrNotOwner`. Solo un admin llega aquí. No se consulta si el usuario existe.
4. `ParseMainCurrency`. Si falla, `ValidationError`.
5. `SetMainCurrency`.

`GetPreferences` aplica los pasos 1 y 2, y después busca al usuario.

### Contrato HTTP — `internal/users/adapter/in/http/`

Ambas rutas exigen sesión, con roles `user` y `admin`.

| Ruta | Cuerpo | Éxito |
| --- | --- | --- |
| `GET /api/v1/users/:id/preferences` | — | `200 {"preferences":{"main_currency":"COP"}}` |
| `PUT /api/v1/users/:id/preferences` | `{"main_currency":"USD"}` | `200 {"preferences":{"main_currency":"USD"}}` |

| Falla | Respuesta |
| --- | --- |
| Sin sesión | `401` |
| `:id` mal formado o cuerpo que no es JSON válido | `400` |
| Otro usuario, sin rol de admin | `404`, igual que un usuario inexistente |
| Un admin cambia la de otro usuario | `403 "Solo el propio usuario puede cambiar sus preferencias."` |
| Moneda ausente, vacía o no admitida | `422` con `fields.main_currency` |
| Falla interna | `500` genérico |

El perfil (`GET`, `PUT` y el listado de `/api/v1/users`) no cambia y no incluye la moneda.

## 4. Impacto en seguridad

- **Datos que toca:** moneda principal (Confidencial, "Preferencias" en SEC-0 §1).
- **Quién puede acceder:** la leen el propio usuario y un admin. La cambia solo el propio usuario.
- **Cambio en SEC-0:** el nivel Confidencial dice que solo lo ve el propio usuario. Se agrega a la fila "Preferencias" la excepción: un admin puede verlas para dar soporte, pero no cambiarlas. No cambia nada para los datos financieros: un admin sigue sin verlos.
- **Escenarios de SEC-0:**
  - A2 (datos ajenos): autorización en `application` con `in.Actor`.
  - A11 (errores de conversión): cambiar la moneda no toca ningún monto.
  - A14 (información interna): errores genéricos.
- **Controles:**
  - C1. Un usuario no puede leer ni cambiar las preferencias de otro. Recibe el mismo `404` que para un usuario inexistente.
  - C2. Un admin puede leerlas, pero al cambiar las de otro usuario recibe `403`.
  - C3. Solo se guarda una moneda de la lista.
  - C4. El `PUT` del perfil no cambia la moneda, ni aunque traiga `main_currency` o se ejecute a la vez que un cambio de preferencias.
  - C5. El perfil y el listado de usuarios no incluyen la moneda.
- **Datos nuevos que se piden:** la moneda principal. Está prevista en SEC-0 §1 y no es de los datos que nunca se piden.
- **Dependencias nuevas:** ninguna.

## 5. Plan de implementación

1. **Documentación de producto y migración** — Anotar la excepción en SEC-0 y las monedas admitidas en el glosario ("Moneda"). Crear la migración 00008. Comprobar que aplica, revierte y deja en COP a los usuarios que ya existen.

2. **Tipo Moneda** — Crear `internal/shared/money/currency.go`. Pruebas: las tres monedas, minúsculas y espacios, vacía, desconocida y un código de tres letras no admitido (C3).

3. **`users`: dominio y repositorio** — Agregar `MainCurrency`, `Preferences`, `ParseMainCurrency`, `ErrNotOwner` y `SetMainCurrency`, y mapear la columna. Pruebas:
   - Un usuario nuevo se guarda con COP.
   - `SetMainCurrency` escribe solo esa columna y `updated_at`, de un usuario no eliminado.
   - `Update` no escribe `main_currency` (C4).

4. **`users`: casos de uso** — Implementar `GetPreferences` y `UpdatePreferences`. Pruebas:
   - El propio usuario lee y cambia.
   - Otro usuario recibe `ErrUserNotFound` en ambas, sin tocar el repositorio (C1).
   - Un admin lee; al cambiar la de otro recibe `ErrNotOwner` sin escribir; la suya sí la cambia (C2).
   - Una moneda no admitida no se guarda (C3).

5. **Rutas** — Agregar handlers, DTO y traducción de errores. Pruebas con el servicio real:
   - Las respuestas exactas de la sección 3.
   - El `404` es idéntico para un usuario ajeno y uno inexistente (C1).
   - El perfil y el listado no contienen `main_currency`, y el `PUT` del perfil la ignora (C4, C5).

6. **`CLAUDE.md`** — Describir `internal/shared/money` y la única escritura de la moneda principal.

## 6. Criterios de aceptación

- [x] `make ci` y `make golangci` pasan. (`golangci` en el CI si no está instalado en local)
- [x] `make arch` pasa, e `internal/shared/money` importa solo la librería estándar.
- [x] La migración 00008 aplica y revierte limpio, y deja en COP a un usuario creado antes de ella. (prueba manual y job Migraciones)
- [x] De punta a punta: un usuario nuevo tiene COP, la cambia a USD y la lectura siguiente devuelve USD. (prueba manual)
- [x] `usd` y ` USD ` se guardan como `USD`. (prueba de dominio y prueba manual)
- [x] Sin `main_currency`, vacía, `JPY` o `XYZ`, el `PUT` responde `422` con `fields.main_currency`, y la moneda no cambia. (C3; prueba de handler y prueba manual)
- [x] Un usuario recibe el mismo `404` con el ID de otro usuario y con uno inexistente, en `GET` y en `PUT`. (C1; pruebas de aplicación y de handler, y prueba manual)
- [x] Un admin lee las preferencias de otro usuario (`200`) y recibe `403` al cambiarlas. Las suyas sí las cambia. (C2; pruebas de aplicación y prueba manual)
- [x] Sin sesión, ambas rutas responden `401`. (prueba manual)
- [x] `PUT /api/v1/users/:id` con `main_currency` no la cambia. Uno que leyó al usuario antes de un cambio de preferencias no restaura la anterior. (C4; prueba de repositorio y prueba manual)
- [x] El perfil y el listado de usuarios no contienen `main_currency`. (C5; prueba de handler y prueba manual)
- [x] SEC-0 y el glosario reflejan lo decidido.

## 7. Decisiones

**Confirmadas por la persona (2027-01-01):**

- **Sí:** solo COP, USD y EUR. Son las del glosario; agregar otra es un cambio pequeño en el código.
- **No:** una lista más larga ni todo ISO 4217. Incluye monedas sin tasa pública y con decimales poco comunes.
- **Sí:** se elige después del registro, con COP por defecto. El registro sigue igual de corto.
- **Sí:** un admin puede verla, pero no cambiarla. Exige ajustar SEC-0.
- **Sí:** `403` para el admin que intenta cambiarla. Ya puede verla, así que un `404` sería confuso y no ocultaría nada.
- **Sí:** ruta propia de preferencias. El perfil no cambia, y ahí cabrá la zona horaria.
- **Sí:** columna en `users`, con su propia escritura.
- **No:** tabla `user_preferences`. Habría que crear la fila de cada usuario para guardar uno o dos datos.
- **Sí:** el tipo Moneda define solo el código y la lista. Los decimales los decide Cuentas, la primera spec que guarda dinero.
- **No:** ruta con la lista de monedas. Son tres y no hay frontend; el `422` las nombra.

**Técnicas, propuestas en esta spec (revisar al aprobar):**

- **Sí:** la base valida solo la forma del código (tres letras mayúsculas). Agregar una moneda no exige migración.
- **Sí:** aceptar minúsculas y espacios, y guardar siempre en mayúsculas.
- **Sí:** el campo ausente lo valida el dominio, no el binding. Así el `422` lo llama `main_currency`, sin depender del issue #44.
- **Sí:** el `403` del admin sale sin consultar si el usuario existe. Un admin ya puede averiguarlo con `GET`.
- **Sí:** el `PUT` del perfil ignora `main_currency`, como cualquier campo desconocido. El correo se rechaza con `422` porque antes sí se cambiaba ahí; la moneda nunca.
- **Sí:** el paquete se llama `money` y no `currency`, porque ahí irá también el tipo Monto.

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| Quitar una moneda de la lista dejaría usuarios con un código no admitido. | Nunca se quita una moneda sin una migración que reasigne a sus usuarios. Queda como comentario en el código. |
| La fuente de tasas podría no publicar alguna de las tres. | COP, USD y EUR son de las más publicadas. Se confirma en la spec de HU-24 (A18). |

## Lo que **no** está en esta spec

- Elegir la moneda al registrarse.
- Zona horaria.
- Montos, decimales y redondeo.
- Tasas de cambio y conversión.
- Más monedas, ni una ruta que las liste.

Cada uno, si llega, va en su propia spec.
