# SPEC 09 — Saber quién tiene la sesión

> **Estado:** Implementado
> **Tipo:** feat
> **Depende de:** SPEC 04, SPEC 07, SPEC 08
> **Historias:** —
> **Capacidades:** CAP-02, CAP-04
> **Fecha:** 2027-01-02
> **Objetivo:** Que el cliente sepa quién es el usuario de la sesión, al entrar y al volver a abrir la app.

## 1. Por qué existe esta spec

El perfil, las preferencias y el cambio de correo usan rutas con el id del usuario: `/api/v1/users/:id/...`. Pero ninguna ruta le dice al usuario su propio id. El login devuelve solo el token, y el token es aleatorio: no contiene datos. Hoy hay que sacar el id de la base de datos.

No hay una historia propia en `alcance.md`. Es lo que falta para que un cliente pueda usar HU-03, HU-20 y HU-25 sin ayuda externa.

Hay dos momentos distintos:

- **Al entrar**, el login ya sabe quién es el usuario y puede decirlo.
- **Al volver a abrir la app** con una sesión guardada no hay login. El cliente solo tiene el token y necesita preguntar.

## 2. Alcance

**Entra:**

- `GET /api/v1/users/me` devuelve el perfil del usuario de la sesión, con el mismo formato que `GET /api/v1/users/:id`.
- `POST /api/v1/login` devuelve también `user_id`, además de `token`.
- El catálogo de la API, la colección de Postman y el README reflejan ambos cambios.

**Fuera de alcance (para specs futuras):**

- `me` en otras rutas: `PUT /users/me`, `/users/me/preferences` o `/users/me/email-change`.
- Incluir la moneda principal u otras preferencias en el perfil.
- Devolver el correo, el nombre o el rol en el login.
- Listar las sesiones abiertas.

## 3. Modelo de datos

Sin cambios de esquema y sin migración. No se guarda ningún dato nuevo.

### `auth`

**Puerto de entrada** — `internal/auth/port/in/`

```go
// Login abre una sesión y devuelve su token en claro y el usuario que entró.
Login(ctx context.Context, cmd LoginCommand) (LoginResult, error)

// LoginResult es una sesión recién abierta. Token solo existe aquí y en la
// respuesta al cliente: la base guarda su hash.
type LoginResult struct {
	Token  string
	UserID uuid.UUID
}
```

Ante cualquier error, `Login` devuelve un `LoginResult` vacío. El orden de las comprobaciones no cambia.

**HTTP** — `LoginResponse` agrega `UserID uuid.UUID` con `json:"user_id"`.

### `users`

No hay caso de uso nuevo. El handler `GetMe` toma el actor de la sesión con `actorFrom` y llama a `GetByID(ctx, actor, actor.ID)`. No lee ningún id de la petición.

### Contrato HTTP

| Ruta | Acceso | Éxito |
| --- | --- | --- |
| `GET /api/v1/users/me` | Sesión, roles `user` y `admin` | `200 {"user":{...}}`, igual que `GET /api/v1/users/:id` |
| `POST /api/v1/login` | Pública | `200 {"token":"...","user_id":"<uuid>"}` |

| Falla de `GET /api/v1/users/me` | Respuesta |
| --- | --- |
| Sin sesión, o sesión cerrada o vencida | `401` |
| Usuario eliminado entre la validación de la sesión y la lectura | `404` |
| Falla interna | `500` genérico |

Las fallas del login no cambian, y ninguna incluye `user_id`.

`/users/me` y `/users/:id` conviven: Gin prefiere la ruta fija. `me` no es un UUID válido, así que no oculta a ningún usuario. `PUT` y `DELETE` sobre `/users/me` siguen respondiendo `400`, como hoy; en `DELETE`, quien no es admin recibe antes su `403`.

## 4. Impacto en seguridad

- **Datos que toca:** el perfil del propio usuario (nombre y correo) y su id. No expone ningún dato que el usuario no pueda leer ya con `GET /api/v1/users/:id`.
- **Quién puede acceder:** cada usuario, solo a lo suyo. La ruta no acepta un id, así que no se puede pedir el de otro.
- **Escenarios de SEC-0:**
  - A2 (datos ajenos): el id sale de la sesión validada, nunca de la petición.
  - A5 (enumeración de usuarios): `user_id` solo aparece cuando el login tiene éxito.
  - A14 (información interna): errores genéricos.
- **Controles:**
  - C1. `GET /users/me` devuelve siempre al usuario de la sesión, e ignora cualquier id que llegue en la petición.
  - C2. Un login fallido nunca contiene `user_id`: ni con credenciales inválidas, ni con usuario inactivo, ni con correo sin verificar. El `401` de un correo que no existe y el de una contraseña incorrecta siguen siendo idénticos.
  - C3. La ruta exige sesión. Sin ella responde el mismo `401` que las demás.
  - C4. La respuesta no incluye la contraseña, su hash ni la moneda principal.
- **Datos nuevos que se piden:** ninguno.
- **Dependencias nuevas:** ninguna.

## 5. Plan de implementación

1. **`auth`: el login devuelve el usuario** — Cambiar `Login` a `LoginResult`, agregar `user_id` a la respuesta y documentarlo en `openapi.yaml`. Actualizar las pruebas existentes. Pruebas nuevas:
   - Un login correcto devuelve el id del usuario que entró.
   - Cada error devuelve un `LoginResult` vacío, y su respuesta HTTP no contiene `user_id` (C2).

2. **`users`: `GET /api/v1/users/me`** — Agregar el handler, la ruta y su entrada en `openapi.yaml`. Pruebas con el servicio real:
   - La respuesta es idéntica a la de `GET /users/:id` con el propio id, para un `user` y para un `admin`.
   - Un id en la query no cambia el resultado (C1).
   - Sin sesión responde `401` (C3).
   - La respuesta no contiene `password` ni `main_currency` (C4).
   - Un caso de contrato por cada código documentado.

3. **Colección de Postman y documentación** — Requiere que la colección de Postman ya esté en `main`.
   - Agregar la petición *Mi perfil* (`GET /users/me`).
   - *Iniciar sesión* guarda también `user_id`, para que no haya que llenarlo a mano.
   - Quitar del README y de la colección la explicación de cómo sacar el id de la base, y describir la ruta en `CLAUDE.md`.

## 6. Criterios de aceptación

- [x] `make ci` y `make golangci` pasan. (`golangci` en el CI si no está instalado en local)
- [x] De punta a punta: un usuario nuevo se registra, confirma su correo y entra; con el `user_id` del login lee sus preferencias, sin consultar la base. (prueba manual)
- [x] `GET /users/me` devuelve lo mismo que `GET /users/:id` con el propio id, para un `user` y un `admin`. (C1; prueba de handler y prueba manual)
- [x] `GET /users/me?id=<otro usuario>` devuelve al usuario de la sesión. (C1; prueba de handler y prueba manual)
- [x] Sin token, con un token inventado y tras cerrar la sesión, responde `401`. (C3; prueba manual)
- [x] Un login con contraseña incorrecta, con un correo que no existe, con usuario inactivo o con correo sin verificar no contiene `user_id`. Los dos primeros son idénticos. (C2; pruebas de aplicación y de handler, y prueba manual)
- [x] `GET /users/me` no contiene `password` ni `main_currency`. (C4; prueba de handler)
- [x] `GET /users/:id` responde igual que antes, y `PUT` y `DELETE` sobre `/users/me` responden `400` a un admin. (prueba de handler)
- [x] El catálogo incluye la ruta nueva y `user_id`, y las pruebas de rutas, de contrato y de la colección pasan.
- [x] En la colección de Postman, *Iniciar sesión* llena `user_id`, y las peticiones de la carpeta *Mi usuario* funcionan sin editar variables. (ejecución de la colección)

## 7. Decisiones

**Confirmadas por la persona (2027-01-02):**

- **Sí:** solo `GET /users/me`. Con el id, el cliente usa las rutas que ya existen.
- **No:** `me` en todas las rutas del usuario. Duplicaría cinco rutas en el catálogo, la colección y las pruebas.
- **Sí:** el mismo formato de perfil que `GET /users/:id`. Hay un solo formato de usuario en la API.
- **No:** incluir las preferencias. Cada preferencia nueva cambiaría el perfil.
- **Sí:** el login devuelve `user_id`. Ahorra una petición después de entrar.

**Técnicas, propuestas en esta spec (revisar al aprobar):**

- **Sí:** `user_id` y no un objeto `user` en el login. El login lee solo las columnas que necesita para autenticar, y así no cambia.
- **Sí:** reutilizar `GetByID`. La autorización y la lectura ya están probadas ahí.
- **Sí:** el `404` se mantiene si el usuario se elimina justo durante la petición. Es un caso de milisegundos: eliminar a un usuario cierra sus sesiones, y la siguiente petición da `401`.
- **No:** un tope de intentos propio. La ruta exige sesión y no revela nada que se pueda adivinar.

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| La colección de Postman todavía no está en `main`. | El paso 3 va al final. Antes de empezarlo se actualiza la rama con `main`. |
| Un cliente que rechace campos desconocidos fallaría con `user_id`. | Todavía no hay clientes publicados. Agregar un campo es compatible con los que ignoran lo que no conocen. |

## Lo que **no** está en esta spec

- `me` en otras rutas.
- Preferencias dentro del perfil.
- Más datos del usuario en el login.
- Lista de sesiones abiertas.

Cada uno, si llega, va en su propia spec.
