# SPEC 06 — Recuperar la contraseña

> **Estado:** Implementado
> **Tipo:** feat
> **Depende de:** SPEC 01, SPEC 02, SPEC 03, SPEC 04, SPEC 05
> **Historias:** HU-04
> **Capacidades:** CAP-03 (solo recuperar)
> **Fecha:** 2027-01-01
> **Objetivo:** Que un usuario que olvidó su contraseña ponga una nueva con un código que recibe en su correo, sin que la API revele qué correos existen.

## 1. Por qué existe esta spec

Hoy quien olvida su contraseña pierde el acceso. Las piezas para resolverlo ya existen: códigos de un solo uso (SPEC 02), avisos por correo (SPEC 03), cierre de sesiones (SPEC 04) y topes de intentos (SPEC 05). Esta spec las une.

También resuelve un caso de registro: si alguien registró un correo ajeno con su propia contraseña, el dueño del correo la reemplaza y queda con el usuario. Mientras el correo no esté confirmado, nadie pudo entrar, así que no hay datos de otra persona.

## 2. Alcance

**Entra:**

- `POST /api/v1/password-reset` con `{email}` envía un código al correo, si tiene un usuario activo.
- `POST /api/v1/password-reset/confirm` con `{email, code, new_password}` cambia la contraseña.
- La contraseña nueva cumple la política de SPEC 01.
- Al cambiarla:
  - se cierran todas las sesiones del usuario;
  - el correo queda verificado, si no lo estaba;
  - se reinician los topes de login de ese correo;
  - se envía un aviso al mismo correo.
- El usuario entra después con `POST /api/v1/login`. Recuperar no abre una sesión.
- Se aplican los topes de códigos de SPEC 05, sin reglas nuevas.

**Fuera de alcance (para specs futuras):**

- Cambiar la contraseña con la sesión abierta (resto de CAP-03).
- Enlace en el correo en vez de código.
- Recuperar el acceso sin el correo, o por un admin.
- Impedir que se repita una contraseña anterior.
- Segundo factor.
- Registro de eventos de seguridad (SEC-3).

## 3. Modelo de datos

**Migración:** ninguna. `email_verifications.purpose` admite un propósito nuevo, y el índice único `(user_id, purpose)` permite un solo código de recuperación vivo por usuario.

### `verification`

**Dominio:** `PurposePasswordReset = "password_reset"`. Las reglas del código no cambian: 6 dígitos, 15 minutos, 5 intentos, 60 segundos entre códigos y un solo uso.

**Puerto de entrada** — se agrega a `VerificationService`, sin ruta HTTP:

```go
// StartPasswordReset guarda un código y lo envía. Devuelve
// ErrResendTooSoon si no pasó el cooldown.
StartPasswordReset(ctx context.Context, userID uuid.UUID, email string) error
// CheckPasswordReset cuenta un intento y valida el código sin gastarlo. El
// código solo sirve para el correo al que se envió. Devuelve su ID, o
// ErrInvalidCode ante cualquier falla de negocio.
CheckPasswordReset(ctx context.Context, userID uuid.UUID, email, code string) (uuid.UUID, error)
// SpendCode gasta un código ya validado. Si otra petición lo gastó
// primero, devuelve ErrInvalidCode.
SpendCode(ctx context.Context, codeID uuid.UUID) error
```

Validar y gastar van separados por la política de contraseñas. Parte de ella compara con el nombre del usuario, y esa respuesta solo se puede dar a quien ya mostró un código correcto.

**Puerto de salida:** `EmailSender` agrega `SendPasswordResetCode(ctx, to, code string) error`.

### `users`

**Dominio** — `internal/users/domain/`

- `ErrInvalidResetCode` y `ErrPasswordResetTooSoon` son sentinelas nuevos. El segundo es interno.
- `ParseEmail(raw string) (string, error)` normaliza y valida un correo. Los errores van en `email`.

**Puerto de entrada** — `internal/users/port/in/user_service.go`

```go
RequestPasswordReset(ctx context.Context, cmd RequestPasswordResetCommand) error
ResetPassword(ctx context.Context, cmd ResetPasswordCommand) error

type RequestPasswordResetCommand struct {
	Email    string
	ClientIP string
}
type ResetPasswordCommand struct {
	Email       string
	Code        string
	NewPassword string
	ClientIP    string
}
```

No reciben `Actor`: la persona no puede iniciar sesión.

**Puertos de salida** — `internal/users/port/out/`

```go
type PasswordResetVerifier interface {
	Start(ctx context.Context, userID uuid.UUID, email string) error // ErrPasswordResetTooSoon
	Check(ctx context.Context, userID uuid.UUID, email, code string) (codeID uuid.UUID, err error) // ErrInvalidResetCode
	Spend(ctx context.Context, codeID uuid.UUID) error // ErrInvalidResetCode
}

type PasswordChangeNotifier interface {
	SendPasswordChangedNotice(ctx context.Context, to string) error
}

// AttemptLimiter agrega Reset(ctx, key).

// UserRepository agrega:
// SetPassword escribe la contraseña y, si estaba en NULL, email_verified_at.
// Solo de un usuario activo y no eliminado; si no, ErrUserNotFound.
SetPassword(ctx context.Context, id uuid.UUID, hash string, verifiedAt time.Time) error
```

`UserRepository.Update` deja de escribir la columna `password`. `SetPassword` es la única escritura de la contraseña de un usuario existente.

**Orden de `RequestPasswordReset`:**

1. `ParseEmail`. Si es inválido, `ValidationError`.
2. `Take` de `code_request.account` (correo) y `code_request.ip`.
3. `FindByEmail`. Si no existe o está inactivo, termina en `nil`.
4. `Start`. `ErrPasswordResetTooSoon` termina en `nil`.

**Orden de `ResetPassword`:**

1. `ParseEmail` y `ValidatePassword` con el correo, pero sin el nombre. Si algo falla, `ValidationError` en `email` o `new_password`. No depende de si el usuario existe.
2. `Take` de `code_confirm.account` (correo) y `code_confirm.ip`.
3. `FindByEmail`. Si no existe o está inactivo, `ErrInvalidResetCode`.
4. `Check` del código. Si es correcto, `GiveBack` del paso 2.
5. `ValidatePassword` completa, con nombre y apellido. Si falla, `ValidationError`, y el código sigue sirviendo.
6. Hash de la contraseña nueva.
7. `Spend` del código.
8. `RevokeAll` de las sesiones. Si falla, devuelve el error y la contraseña no cambia.
9. `SetPassword`. `ErrUserNotFound` se convierte en `ErrInvalidResetCode`.
10. `RevokeAll` otra vez, por si alguien entró con la contraseña anterior entre los pasos 8 y 9.
11. `Reset` de `login.email` y de `login.email_ip` con la IP de la petición.
12. `SendPasswordChangedNotice`.

Si fallan los pasos 10 a 12, se registra el `userID` o la regla, y la respuesta sigue siendo de éxito: la contraseña ya cambió.

Los pasos 10 a 12 no se cancelan si el cliente se desconecta: la contraseña ya cambió, y el segundo cierre de sesiones tiene que ocurrir. (Agregado durante la implementación, con aprobación de la persona.)

### Adaptadores y `main`

- `internal/shared/email`: agrega los dos correos, con las protecciones de SPEC 02 y envío asíncrono.
  - **Código.** Asunto: `"Tu código para cambiar la contraseña de Finanzas-Go"`. Cuerpo: el código, su vencimiento y `"Si no lo pediste, ignora este correo y no compartas el código con nadie: tu contraseña no cambia."`
  - **Aviso.** Asunto: `"Tu contraseña de Finanzas-Go cambió"`. Cuerpo: `"La contraseña de tu usuario de Finanzas-Go cambió y se cerraron todas las sesiones. Si no fuiste tú, alguien más tiene acceso a tu correo."`
- `cmd/finanzas/password_reset_adapter.go` implementa `PasswordResetVerifier` sobre `verification` y traduce los sentinelas, como `email_change_adapter.go`.

### Contrato HTTP — `internal/users/adapter/in/http/`

| Ruta | Cuerpo | Éxito |
| --- | --- | --- |
| `POST /api/v1/password-reset` | `{"email"}` | `202 {"message":"Si el correo tiene un usuario, te enviamos un código para cambiar la contraseña."}` |
| `POST /api/v1/password-reset/confirm` | `{"email","code","new_password"}` | `200 {"message":"Contraseña actualizada. Ya puedes entrar con la nueva."}` |

| Falla | Respuesta |
| --- | --- |
| Falta un campo, correo con formato inválido o contraseña que no cumple la política | `422` con `fields` |
| Código incorrecto, vencido, usado, agotado, mal formado o inexistente, o usuario desconocido, inactivo o eliminado | `400 invalid_code "El código no es válido o ya venció. Pide uno nuevo."` |
| Tope de intentos | `429 rate_limited` con `Retry-After` |
| Falla interna | `500` genérico |

Pedir otro código antes de 60 segundos responde el mismo `202` y no envía nada, como `resend` en SPEC 02.

## 4. Impacto en seguridad

- **Datos que toca:**
  - Contraseña nueva, su hash y el código (Restringido, SEC-0 §1).
  - Correo y `email_verified_at` (Confidencial).
- **Quién puede acceder:** ambas rutas son públicas. Solo cambia la contraseña quien recibe el código en el correo del usuario.
- **Escenarios de SEC-0:**
  - A4 (fuerza bruta): 5 intentos por código, 15 códigos incorrectos por hora y correo, y 5 pedidos por hora y correo.
  - A5 (correos registrados): respuestas uniformes.
  - A13 (sesión robada): se cierran todas las sesiones.
  - A14 (información interna): errores genéricos.
  - A16 (abuso): topes a los correos enviados.
- **Controles:**
  - C1. La contraseña cambia solo con un código válido, enviado al correo actual de ese usuario.
  - C2. Pedir el código responde el mismo `202` para un correo registrado, desconocido, inactivo, eliminado o en espera. Solo el primero recibe un correo.
  - C3. Toda falla de código o de usuario en `confirm` responde el mismo `400`.
  - C4. La política que depende del nombre se aplica solo después de un código correcto.
  - C5. El código hereda las reglas de SPEC 02, sirve una sola vez aun con peticiones simultáneas y no vale para otro propósito.
  - C6. Un código enviado a un correo que el usuario ya cambió deja de servir.
  - C7. Todas las sesiones se cierran. Si no se pueden cerrar antes del cambio, la contraseña no cambia.
  - C8. Un `PUT` simultáneo no restaura la contraseña anterior.
  - C9. El correo se marca como verificado solo junto con el cambio de contraseña.
  - C10. Se reinician solo los topes de login de ese correo. El tope por IP sigue.
  - C11. Ningún log contiene el correo, el código, la contraseña ni su hash.
- **Datos nuevos que se piden:** ninguno.
- **Dependencias nuevas:** ninguna.

## 5. Plan de implementación

1. **Glosario y dominio de `verification`** — Ampliar "Código de verificación" para incluir la recuperación. Agregar `PurposePasswordReset`. Prueba: conserva la misma política que los otros propósitos.

2. **Correos** — Agregar `SendPasswordResetCode` y `SendPasswordChangedNotice` a `SMTPSender` y `AsyncSender`. Pruebas: texto exacto, mismas protecciones y log sin destinatario ni código (C11).

3. **`verification`: aplicación** — Implementar `StartPasswordReset`, `CheckPasswordReset` y `SpendCode`, reutilizando `replaceCode` y `checkCode`. Pruebas:
   - Cada falla de código devuelve `ErrInvalidCode` y no lo gasta (C3).
   - Un código de otro propósito no sirve, ni al revés (C5).
   - Un código guardado para otro correo no sirve (C6).
   - Validar dos veces no lo gasta; gastarlo dos veces falla la segunda (C5).

4. **`users`: dominio y repositorio** — Agregar `ParseEmail`, los sentinelas y `SetPassword`. Quitar `password` de `Update`. Pruebas del SQL:
   - `SetPassword` escribe contraseña y `email_verified_at`, conserva una fecha anterior y exige usuario activo y no eliminado (C1, C9).
   - `Update` no escribe `password` (C8).

5. **`users`: pedir el código** — Agregar los puertos, `RequestPasswordReset`, el adaptador en `cmd/finanzas` y la conexión en `main`. Pruebas:
   - Desconocido, inactivo y en espera devuelven `nil` sin enviar, con las mismas llamadas al limitador (C2).
   - Con tope no busca al usuario.
   - El adaptador traduce los sentinelas y deja pasar los demás errores.

6. **`users`: cambiar la contraseña** — Implementar `ResetPassword`. Pruebas:
   - El orden exacto de la sección 3.
   - Una contraseña débil falla igual con un correo desconocido, sin contar intentos (C4).
   - Una contraseña con el nombre falla solo con un código correcto, y no lo gasta (C4).
   - Si cerrar las sesiones falla, no cambia la contraseña (C7).
   - Si fallan los pasos 10 a 12, devuelve `nil`, y el log no contiene datos personales (C11).
   - Reinicia `login.email` y `login.email_ip`, y no `login.ip` (C10).

7. **Rutas** — Agregar handlers, DTO y traducción de errores. Pruebas con el servicio real:
   - El `202` es idéntico byte a byte en todos los casos (C2).
   - El `400` es idéntico byte a byte en todas las fallas (C3).
   - `422`, `429` y `500` según la tabla.

8. **Documentación** — Actualizar `CLAUDE.md`: la única escritura de la contraseña y el adaptador nuevo.

## 6. Criterios de aceptación

- [x] `make ci` pasa.
- [x] `make arch` pasa, y `users` y `verification` no se importan entre sí.
- [x] De punta a punta con Postgres y Mailpit: pedir el código (`202`), cambiar la contraseña (`200`), entrar con la nueva (`200`) y no poder con la anterior (`401`). (C1; prueba manual)
- [x] El `202` es idéntico para un correo registrado, desconocido, inactivo, eliminado y en espera. Solo el registrado recibe un correo. (C2; prueba de handler y prueba manual)
- [x] El `400` es idéntico para un código incorrecto, vencido, usado, agotado y mal formado, y para un usuario desconocido, inactivo o eliminado. (C3; prueba de handler y prueba manual)
- [x] Con un código incorrecto, una contraseña que contiene el nombre responde `400`, no `422`. Con el correcto responde `422`, y el mismo código sirve después con otra contraseña. (C4; pruebas de aplicación y prueba manual)
- [x] De 10 confirmaciones simultáneas con el código correcto, una responde `200`. Un código de registro o de cambio de correo no sirve aquí, ni al revés. (C5; pruebas de aplicación y prueba manual)
- [x] Un código pedido antes de cambiar el correo no sirve después. (C6; prueba de aplicación y prueba manual)
- [x] Tras el cambio, todas las sesiones anteriores dan `401`. Si no se pueden cerrar, la contraseña no cambia y responde `500`. (C7; prueba de aplicación y prueba manual)
- [x] Un `PUT` que leyó al usuario antes del cambio no restaura la contraseña anterior. (C8; prueba de repositorio y prueba manual)
- [x] Un usuario sin verificar que recupera puede entrar, y su contraseña de registro ya no sirve. Uno verificado conserva su fecha. (C9; prueba de repositorio y prueba manual)
- [x] Con el tope de login alcanzado para correo + IP y para el correo, el usuario entra apenas cambia la contraseña. El contador por IP no cambia. (C10; prueba de aplicación y prueba manual)
- [x] Los topes de códigos de SPEC 05 se aplican a las dos rutas. (prueba de aplicación y prueba manual)
- [x] El usuario recibe un solo aviso al terminar. Con el SMTP caído, el cambio se mantiene y responde `200`. (pruebas y prueba manual)
- [x] Ningún log contiene el correo, el código, las contraseñas ni sus hashes. (C11; pruebas y búsqueda en los logs de la prueba manual)
- [x] El glosario incluye la recuperación en "Código de verificación".

## 7. Decisiones

**Confirmadas por la persona (2027-01-01):**

- **Sí:** código de 6 dígitos. Reutiliza lo que ya existe y no necesita un frontend.
- **No:** enlace con un token largo. Requiere la URL de un frontend que no existe.
- **Sí:** solo recuperar. Cambiarla con la sesión abierta es otra historia.
- **Sí:** cerrar todas las sesiones antes de cambiar la contraseña. Quien había entrado queda afuera.
- **No:** abrir una sesión al terminar. El código del correo no debe servir para entrar.
- **Sí:** un usuario sin verificar recupera y queda verificado. El código prueba lo mismo que el del registro, y reemplaza la contraseña de quien hubiera registrado un correo ajeno.
- **No:** dejarlo sin verificar, ni negarle el envío. Lo primero repite un trámite; lo segundo deja al dueño del correo sin salida.
- **Sí:** reiniciar los topes de login de ese correo. Ya demostró ser el dueño, y la contraseña atacada dejó de existir.
- **Sí:** un aviso al terminar.
- **Sí:** dos rutas, `/password-reset` y `/password-reset/confirm`.
- **No:** tres pasos. Exige un token intermedio que también habría que proteger.

**Técnicas, propuestas en esta spec (revisar al aprobar):**

- **Sí:** las rutas viven en `users`. La contraseña es una columna de su tabla, y solo `users` la escribe.
- **Sí:** validar el código y gastarlo por separado. Una contraseña rechazada por la política no obliga a pedir otro código.
- **Sí:** una contraseña rechazada por contener el nombre gasta uno de los 5 intentos del código, pero no cuenta para el tope por hora.
- **Sí:** ligar el código al correo al que se envió. Quien conserve el buzón anterior no puede usarlo tras un cambio de correo.
- **Sí:** silencio dentro de los 60 segundos. La ruta es pública, y un `429` distinto revelaría que el correo existe.
- **Sí:** cerrar las sesiones otra vez después del cambio. Cubre a quien entre con la contraseña anterior en ese instante.
- **Sí:** aceptar que la nueva sea igual a la anterior. Rechazarla no agrega seguridad a quien ya demostró ser el dueño.
- **Sí:** reutilizar las reglas `code_request.*` y `code_confirm.*`. El registro y la recuperación comparten cupo por correo.
- **Sí:** un correo con texto propio. Quien no pidió cambiar su contraseña debe entender qué está en juego.

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| Quien controle el correo del usuario controla el usuario. | Es propio de recuperar por correo. Un segundo factor va en otra spec. |
| Un tercero puede pedir códigos para un correo ajeno, y cada uno invalida el anterior. | Como máximo 5 por hora, y el correo explica que se puede ignorar. El código más reciente siempre sirve. |
| Un tercero puede gastar los 5 intentos de un código, o los 15 por hora del correo, y demorar la recuperación. | Se pide otro código o se espera una hora. Las sesiones abiertas siguen sirviendo. |
| El tiempo de respuesta varía un poco entre un correo registrado y uno desconocido. | Son milisegundos de base de datos; el envío es asíncrono y el hash solo se calcula con un código correcto. Riesgo aceptado, como en SPEC 02. |
| Un login que empezó antes del cambio puede abrir una sesión justo después del segundo cierre. | La ventana dura lo que tarda una comparación de bcrypt. `logout/all` la cierra. |
| Si algo falla después de gastar el código, hay que pedir otro. | Es el lado seguro: un código nunca se usa dos veces. |

## Lo que **no** está en esta spec

- Cambiar la contraseña con la sesión abierta.
- Enlace de recuperación.
- Recuperar sin el correo o por un admin.
- Historial de contraseñas.
- Segundo factor.
- Registro de eventos de seguridad.

Cada uno, si llega, va en su propia spec.
