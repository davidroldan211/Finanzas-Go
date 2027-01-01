# SPEC 03 — Cambio de correo con confirmación

> **Estado:** Implementado
> **Tipo:** feat
> **Depende de:** SPEC 01, SPEC 02
> **Historias:** HU-25 (nueva; esta spec la agrega a `alcance.md` en el Paso 1)
> **Capacidades:** CAP-04
> **Fecha:** 2027-01-01
> **Objetivo:** Que un usuario cambie su correo confirmando con un código que el nuevo es suyo, sin que la API revele qué correos existen.

## 1. Por qué existe esta spec

SPEC 02 hizo que el correo verificado sea requisito para iniciar sesión. Esa garantía debe mantenerse cuando el correo cambia: un usuario verificado siempre tiene un correo que demostró controlar.

Hoy el correo es un campo más de `PUT /api/v1/users/:id`. Esta spec lo saca de ahí y le da un flujo propio, con las mismas reglas de SPEC 01 y SPEC 02: código de un solo uso y respuestas que no revelan correos registrados.

Ninguna historia de `alcance.md` cubría el cambio de correo. Esta spec agrega:

- **HU-25:** "Como usuario quiero cambiar mi correo para no perder el acceso si dejo de usar el anterior." (CAP-04)
- CAP-04 pasa a ser "Perfil: nombre, correo, moneda principal, zona horaria".

**Término nuevo**, que se agrega al glosario en el Paso 1:

- **Correo pendiente:** correo nuevo que el usuario pidió usar y todavía no confirma. Mientras tanto, su correo sigue siendo el anterior.

## 2. Alcance

**Entra:**

- `POST /api/v1/users/:id/email-change` con `{new_email, current_password}` inicia el cambio y envía un código al correo nuevo.
- `POST /api/v1/users/:id/email-change/confirm` con `{code}` confirma el código y cambia el correo.
- El correo anterior sigue sirviendo para entrar hasta que se confirma el nuevo.
- Solo el dueño puede cambiar su correo. Un admin puede cambiar el suyo, no el de otro usuario.
- Se exige la contraseña actual para iniciar el cambio.
- Si el correo nuevo ya está registrado, la respuesta es la misma que con uno libre y no se envía ningún correo.
- Pedir otro cambio reemplaza el anterior, como mínimo 60 segundos después. Antes de eso responde `429`.
- Al confirmar, se envía un aviso al correo anterior.
- `PUT /api/v1/users/:id` deja de cambiar el correo. Si el cuerpo trae `email`, responde `422`.

**Fuera de alcance (para specs futuras):**

- Revocar las sesiones abiertas al cambiar el correo. Sirve también para HU-03 y HU-04.
- Ver o cancelar un correo pendiente. El código vence solo a los 15 minutos.
- Que un admin o soporte cambie el correo de alguien que perdió acceso al suyo.
- Cambiar el correo de un usuario que nunca verificó el primero: no puede iniciar sesión.
- Avisar al dueño de un correo ya registrado cuando otro intenta usarlo (diferido por SPEC 01 y 02).
- Deshacer el cambio desde el aviso.
- Canal de contacto en el aviso (antes de F6).
- Limitador de peticiones (A4, A16).

## 3. Modelo de datos

**Migración:** ninguna. `email_verifications.purpose` admite un propósito nuevo, y el índice único `(user_id, purpose)` de la 00005 permite un solo cambio pendiente por usuario. El correo pendiente se guarda en `email_verifications.email`.

### `verification`

**Dominio** — `internal/verification/domain/verification.go`

```go
const PurposeEmailChange = "email_change"

// NewVerification recibe ahora el propósito.
func NewVerification(userID uuid.UUID, email, purpose, codeHash string, now time.Time) *Verification
```

Las reglas del código no cambian: 6 dígitos, 15 minutos, 5 intentos y 60 segundos entre códigos.

**Puerto de entrada** — `internal/verification/port/in/verification_service.go` agrega a `VerificationService`:

```go
// StartEmailChange guarda el código para newEmail y lo envía solo si deliver
// es true. Devuelve ErrResendTooSoon si no pasó el cooldown.
StartEmailChange(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error
// ConfirmEmailChange valida el código, lo marca como usado y devuelve el
// correo que quedó demostrado. Ante cualquier falla de negocio devuelve
// ErrInvalidCode.
ConfirmEmailChange(ctx context.Context, userID uuid.UUID, code string) (string, error)
```

Ninguno de los dos tiene ruta HTTP en `verification`. Los puertos de salida de `verification` conservan sus firmas. `MarkUsed` ahora solo marca un código sin usar; si otra petición lo usó primero, devuelve `ErrCodeAlreadyUsed`, que `ConfirmEmailChange` convierte en `ErrInvalidCode`.

### `users`

**Dominio** — `internal/users/domain/`

- `ApplyUpdate` pierde el parámetro `email`.
- `ParseNewEmail(raw, current string) (string, error)` normaliza y valida con las reglas de SPEC 01. Devuelve `ValidationError` en `new_email` si el formato es inválido o si es igual al actual (`"ese ya es tu correo"`).
- Sentinelas nuevos: `ErrInvalidPassword`, `ErrEmailChangeTooSoon` y `ErrInvalidEmailCode`.

**Puerto de entrada** — `internal/users/port/in/user_service.go`

```go
RequestEmailChange(ctx context.Context, actor Actor, cmd RequestEmailChangeCommand) error
ConfirmEmailChange(ctx context.Context, actor Actor, cmd ConfirmEmailChangeCommand) error

type RequestEmailChangeCommand struct {
	UserID          uuid.UUID
	NewEmail        string
	CurrentPassword string
}
type ConfirmEmailChangeCommand struct {
	UserID uuid.UUID
	Code   string
}
```

- `Actor.IsSelf(userID uuid.UUID) bool` es nuevo: solo el propio usuario, sin excepción para admin.
- `UpdateUserCommand` pierde `Email`.

**Puertos de salida** — `internal/users/port/out/`

```go
type PasswordVerifier interface {
	Matches(plain, hash string) bool // lo satisface security.BcryptHasher
}

type EmailChangeVerifier interface {
	// Start devuelve domain.ErrEmailChangeTooSoon si no pasó el cooldown.
	Start(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error
	// Confirm devuelve domain.ErrInvalidEmailCode ante cualquier falla de negocio.
	Confirm(ctx context.Context, userID uuid.UUID, code string) (newEmail string, err error)
}

type EmailChangeNotifier interface {
	SendEmailChangedNotice(ctx context.Context, to string) error
}

// UserRepository agrega:
// ChangeEmail escribe email y email_verified_at de un usuario no eliminado.
// Devuelve ErrEmailTaken si choca con el UNIQUE y ErrUserNotFound si no hay fila.
ChangeEmail(ctx context.Context, id uuid.UUID, email string, verifiedAt time.Time) error
```

**Adaptador Postgres** — `UserRepository.Update` deja de escribir la columna `email`. `ChangeEmail` es la única escritura del correo de un usuario existente.

**Orden de `RequestEmailChange`:**

1. `actor` es el propio usuario. Si no, `ErrUserNotFound`.
2. El usuario existe, no está eliminado y está activo. Si no, `ErrUserNotFound`.
3. La contraseña actual es correcta. Si no, `ErrInvalidPassword`.
4. El correo nuevo es válido y distinto del actual. Si no, `ValidationError`.
5. `ExistsByEmail(newEmail)`, que cuenta también los eliminados.
6. `EmailChangeVerifier.Start(..., deliver = !existe)`. El código se guarda en ambos casos.

**Orden de `ConfirmEmailChange`:**

1. Los pasos 1 y 2 anteriores.
2. `EmailChangeVerifier.Confirm` devuelve el correo demostrado y deja el código usado.
3. `ChangeEmail(id, newEmail, now)`. `ErrEmailTaken` se convierte en `ErrInvalidEmailCode`.
4. `SendEmailChangedNotice(correoAnterior)`. Si falla, se registra en el log solo el `userID` y se devuelve `nil`.

### Adaptadores compartidos y `main`

- `internal/shared/email/smtp_sender.go` y `async_sender.go` agregan `SendEmailChangedNotice`, con las mismas protecciones que el envío del código: TLS, rechazo de saltos de línea, envío asíncrono y logs sin destinatario.
- El código del cambio usa el `SendVerificationCode` existente, con el mismo texto.
- Texto del aviso. Asunto: `"El correo de tu usuario de Finanzas-Go cambió"`. Cuerpo: `"El correo de tu usuario de Finanzas-Go cambió. Desde ahora se entra con el correo nuevo. Si no fuiste tú, alguien más tiene acceso a tu usuario."`
- `cmd/finanzas/email_change_adapter.go` implementa `users/port/out.EmailChangeVerifier` sobre `verification/port/in.VerificationService`. Traduce `ErrResendTooSoon` a `ErrEmailChangeTooSoon` y `ErrInvalidCode` a `ErrInvalidEmailCode`. Así ningún módulo importa al otro.

### Contrato HTTP — `internal/users/adapter/in/http/`

Ambas rutas nuevas usan `guard("user", "admin")`.

| Ruta | Cuerpo | Éxito |
| --- | --- | --- |
| `POST /api/v1/users/:id/email-change` | `{"new_email","current_password"}` | `202 {"message":"Si el correo está disponible, te enviamos un código para confirmarlo."}` |
| `POST /api/v1/users/:id/email-change/confirm` | `{"code"}` | `200 {"message":"Correo actualizado. Desde ahora entras con el nuevo."}` |
| `PUT /api/v1/users/:id` (cambia) | sin `email` | igual que hoy |

| Falla | Respuesta |
| --- | --- |
| Sin token o token inválido | `401` |
| `:id` mal formado | `400` |
| `:id` de otro usuario (también si el actor es admin), eliminado o inactivo | `404 "Usuario no encontrado."` |
| Contraseña actual incorrecta | `403 invalid_password "La contraseña actual no es correcta."` |
| Falta un campo, correo inválido o igual al actual | `422` con `fields` |
| Menos de 60 segundos desde el código anterior | `429 "Espera un minuto antes de pedir otro código."` |
| Código incorrecto, vencido, usado, agotado, mal formado o inexistente, o correo ocupado | `400 invalid_code "El código no es válido o ya venció. Pide uno nuevo."` |
| `PUT` con `email` | `422` con `fields.email`: `"el correo no se cambia aquí; usa /api/v1/users/:id/email-change"` |

## 4. Impacto en seguridad

- **Datos que toca:**
  - Contraseña actual y código de verificación (Restringido, SEC-0 §1).
  - Correo anterior, correo pendiente y `email_verified_at` (Confidencial).
- **Quién puede acceder:**
  - Solo el dueño inicia y confirma el cambio. Para cualquier otro, también un admin, el recurso responde `404`.
  - Ninguna respuesta incluye el correo pendiente.
- **Escenarios de SEC-0:**
  - A2 (datos ajenos): autorización por `actor` en ambos casos de uso.
  - A4 (fuerza bruta): 5 intentos por código y 60 segundos entre códigos.
  - A5 (enumeración): respuesta uniforme ante un correo ocupado.
  - A13 (sesión robada): contraseña actual obligatoria y aviso al correo anterior.
  - A14 (información interna): la violación de unicidad no llega al cliente.
- **Controles:**
  - C1. Solo el dueño cambia su correo. `Actor.IsSelf` no exceptúa al admin.
  - C2. La contraseña actual se verifica antes de validar o consultar el correo nuevo. Con una contraseña incorrecta no se guarda ni se envía nada.
  - C3. `users.email` cambia únicamente en `ConfirmEmailChange`, junto con `email_verified_at`. `Update` no escribe la columna.
  - C4. Con un correo ocupado (también de un usuario eliminado), la respuesta es idéntica byte a byte a la de uno libre, y no se envía ningún correo.
  - C5. El código se guarda y el cooldown se aplica igual con un correo libre que con uno ocupado. El `429` no permite distinguirlos.
  - C6. `ConfirmEmailChange` responde el mismo `400` en todas las fallas de código, incluido un correo que se ocupó después de pedir el cambio.
  - C7. El código hereda C1, C2, C4 y C5 de SPEC 02: HMAC, nunca en claro fuera del correo, intento contado antes de comparar, vencimiento y un solo uso. De dos confirmaciones simultáneas con el mismo código, solo una lo gasta.
  - C8. Un código de un propósito no sirve para el otro: `/verification/confirm` no acepta uno de cambio de correo, ni al revés.
  - C9. El correo que se escribe es el que se guardó con el código, nunca uno que llegue en la petición de confirmar.
  - C10. El aviso va al correo anterior, solo después de un cambio exitoso, y no incluye el correo nuevo. Si falla, el cambio se mantiene.
  - C11. Ningún log contiene el correo anterior, el nuevo, la contraseña ni el código.
  - C12. Un usuario eliminado o inactivo no puede iniciar ni confirmar, aunque su token siga vigente.
- **Datos nuevos que se piden:** ninguno fuera de la lista permitida de SEC-0 §2.
- **Dependencias nuevas:** ninguna.

## 5. Plan de implementación

1. **Producto** — Agregar HU-25 y ampliar CAP-04 en `Docs/producto/alcance.md` (tabla de capacidades, mapa e historias). Agregar "Correo pendiente" al glosario.

2. **`verification`: dominio** — Agregar `PurposeEmailChange` y el parámetro `purpose` a `NewVerification`; actualizar sus llamadas. Prueba: cada propósito queda en la entidad y conserva TTL, intentos y cooldown.

3. **`verification`: puerto y aplicación** — Implementar `StartEmailChange` y `ConfirmEmailChange`. Extraer de `Confirm` la validación común (vigencia, intento, comparación) para no duplicarla. Pruebas:
   - Con `deliver = false` guarda el código y no llama a `EmailSender` (C5).
   - Dentro del cooldown devuelve `ErrResendTooSoon` sin guardar ni enviar, con `deliver` en `true` y en `false` (C5).
   - Cada falla de código devuelve `ErrInvalidCode` (C6, C7).
   - Un código de registro no confirma un cambio, ni al revés (C8).
   - Devuelve el correo guardado con el código (C9).
   - Si `MarkUsed` falla, devuelve el error y no el correo (C7).

4. **Aviso por correo** — Agregar `SendEmailChangedNotice` a `SMTPSender` y `AsyncSender`, reutilizando el armado del mensaje. Pruebas:
   - El mensaje tiene el asunto y el cuerpo de la sección 3.
   - Un destinatario con `\r\n` da error sin conectar.
   - Un fallo se registra sin el destinatario (C11).

5. **`users`: dominio y repositorio** — Agregar `ParseNewEmail`, los sentinelas y `ChangeEmail`. Pruebas de dominio: formato inválido, más de 254 caracteres e igual al actual con otras mayúsculas dan `fields.new_email`. `ChangeEmail` traduce `23505` a `ErrEmailTaken` con el helper existente, y cero filas a `ErrUserNotFound`.

6. **`users`: puertos y casos de uso** — Agregar los puertos de salida, `Actor.IsSelf`, `RequestEmailChange` y `ConfirmEmailChange`. En el mismo paso, el adaptador `cmd/finanzas/email_change_adapter.go` y la conexión en `NewModule` y `main`, para que compile. Pruebas con stubs:
   - Otro usuario y un admin sobre otro usuario dan `ErrUserNotFound` sin tocar el repositorio (C1).
   - Un admin sobre sí mismo puede.
   - Una contraseña incorrecta no llama a `ExistsByEmail` ni a `Start` (C2).
   - Un correo ocupado llama a `Start` con `deliver = false` y devuelve `nil` (C4).
   - Pedir el cambio nunca llama a `ChangeEmail` (C3).
   - `ErrEmailTaken` en `ChangeEmail` da `ErrInvalidEmailCode`, y no se envía aviso (C6, C10).
   - El aviso va al correo anterior. Si falla, devuelve `nil` y el log no contiene ningún correo (C10, C11).
   - Un usuario inactivo da `ErrUserNotFound` en ambos casos de uso (C12).
   - El adaptador de `main` traduce los dos sentinelas y deja pasar los demás errores.

7. **`users`: rutas** — Agregar los DTO, handlers, rutas y traducción de errores de la sección 3. Pruebas de handler:
   - Correo libre y ocupado dan `202` con cuerpos idénticos byte a byte (C4).
   - Todas las fallas de código dan el mismo `400` byte a byte (C6).
   - `403`, `404`, `422` y `429` según la tabla; sin actor, `401`.

8. **`users`: sacar el correo de `PUT`** — Quitar `Email` de `UpdateUserCommand` y de `ApplyUpdate`, excluir la columna `email` en `Update` del repositorio y quitar la traducción de `ErrEmailTaken` a `409`. El DTO conserva el campo solo para detectarlo y responder `422`. Pruebas:
   - `PUT` con `email` da `422` y no llama al servicio, para un usuario y para un admin (C3).
   - `PUT` sin `email` sigue actualizando nombre y apellido.
   - Las pruebas `TestUpdate_EmailChangedToTakenEmail` y `TestUpdate_EmailUnchanged_DoesNotCheckExistence` se eliminan, porque ese comportamiento ya no existe.

## 6. Criterios de aceptación

- [x] `make ci` pasa.
- [x] `make arch` pasa, y ni `users` ni `verification` importan paquetes del otro módulo.
- [x] De punta a punta con Postgres y Mailpit local: pedir el cambio (`202`), entrar todavía con el correo anterior (`200`), confirmar con el código (`200`), entrar con el nuevo (`200`) y no poder entrar con el anterior (`401`). (prueba manual)
- [x] Un admin que intenta cambiar el correo de otro usuario recibe `404`. (C1; prueba de aplicación)
- [x] Con la contraseña actual incorrecta responde `403 invalid_password` y no se guarda ni envía nada. (C2; pruebas de aplicación y handler)
- [x] Antes de confirmar, `users.email` y `email_verified_at` no cambian. Después, ambos tienen valores nuevos. (C3; prueba de aplicación y prueba manual)
- [x] `PUT /api/v1/users/:id` con `email` responde `422` con `fields.email` y no cambia nada, también para un admin. (C3; prueba de handler)
- [x] Un `PUT` de nombre que leyó al usuario antes de confirmar no restaura el correo anterior. (C3; prueba manual o de repositorio contra Postgres local)
- [x] Con un correo libre, uno registrado y uno de un usuario eliminado, la respuesta es el mismo `202` byte a byte. Solo el libre recibe un correo. (C4; prueba de handler y prueba manual con Mailpit)
- [x] Dos pedidos seguidos responden `202` y `429`, tanto con un correo libre como con uno ocupado. (C5; pruebas de aplicación y prueba manual)
- [x] Las fallas de `confirm` responden el mismo `400` byte a byte, incluido un correo que otro usuario registró después de pedir el cambio. (C6; pruebas de aplicación y handler)
- [x] Tras 5 intentos fallidos, el código correcto responde `400`. Un código vencido o usado, también. De varias confirmaciones simultáneas con el código correcto, solo una responde `200`. (C7; pruebas de aplicación y repositorio, y prueba manual)
- [x] Un código de cambio de correo no sirve en `/api/v1/verification/confirm`, ni uno de registro en `email-change/confirm`. (C8; prueba de aplicación)
- [x] El cuerpo de `confirm` con un campo `new_email` adicional no altera el correo que se guarda. (C9; prueba de handler)
- [x] El correo anterior recibe un solo aviso, que no contiene el nuevo. Con el SMTP caído, el cambio se mantiene y responde `200`. (C10; pruebas y prueba manual)
- [x] Ningún log contiene los correos, la contraseña ni el código. (C11; pruebas y búsqueda en los logs de la prueba manual)
- [x] Un usuario inactivo con un token vigente recibe `404` en ambas rutas. (C12; prueba de aplicación)
- [x] `alcance.md` incluye HU-25 y el correo en CAP-04, y el glosario define "Correo pendiente".

## 7. Decisiones

**Confirmadas por la persona (2027-01-01):**

- **Sí:** el correo cambia al confirmar el código. Un error al escribirlo no deja a nadie sin acceso.
- **No:** cambiar de inmediato y borrar `email_verified_at`. Deja por fuera a quien se equivoque y obliga a revelar si el correo existe.
- **Sí:** pedir la contraseña actual. Una sesión abierta o un token robado no bastan para quedarse con el usuario (A13).
- **Sí:** `202` uniforme y ningún envío si el correo está ocupado. Coherente con SPEC 01 (A5).
- **No:** avisar al dueño del correo ocupado. Permite enviar correos a terceros; sigue diferido.
- **No:** mantener el `409`. Revela qué correos existen.
- **Sí:** solo el dueño cambia su correo. Un admin que pudiera hacerlo podría tomar control de un usuario.
- **No:** que el admin inicie el cambio. Podría proponer un correo propio y confirmarlo.
- **Sí:** aviso al correo anterior, solo al confirmarse. Un correo, sin ruido por intentos fallidos.
- **No:** avisar también al pedirlo. La contraseña ya protege ese paso.
- **Sí:** rutas propias, y `PUT` rechaza `email` con `422`. El cliente se entera de que no cambió.
- **No:** ignorar `email` en silencio, ni iniciar el cambio desde `PUT`.
- **Sí:** las sesiones abiertas siguen vivas. El token lleva el ID del usuario, no el correo. Revocar va en su propia spec.
- **Sí:** HU-25 nueva y CAP-04 ampliada. HU-02 habla solo de usuarios nuevos.
- **Sí:** `429` dentro de los 60 segundos. Quien corrige un error al escribir su correo debe saber que tiene que esperar.
- **No:** `202` en silencio, como `resend`. Allí la ruta es pública y el silencio protege; aquí el actor ya está autenticado y la espera es la suya.
- **Sí:** `403 invalid_password`. El cliente lo distingue del `401` de sesión vencida.
- **Sí:** `422` si el correo nuevo es igual al actual. El usuario ya conoce su propio correo.
- **Sí:** el aviso solo informa. No promete ayuda que hoy no existe.

**Técnicas, propuestas en esta spec (revisar al aprobar):**

- **Sí:** las rutas viven en `users` y `verification` solo maneja el código. El correo es un dato de `users`, y solo `users` escribe su tabla.
- **Sí:** un adaptador en `cmd/finanzas` une los dos módulos y traduce los sentinelas. Ninguno importa al otro.
- **Sí:** guardar el código aunque el correo esté ocupado. Sin esa fila, el `429` delataría qué correos están libres.
- **Sí:** marcar el código como usado antes de cambiar el correo. Si el cambio falla, la persona pide otro código, pero un código nunca se usa dos veces.
- **Sí:** `MarkUsed` atómico, con `used_at IS NULL`. Sin esa condición, dos confirmaciones simultáneas gastaban el mismo código. Agregado durante la implementación, con aprobación de la persona (2027-01-01).
- **Sí:** `ChangeEmail` como escritura propia, y `Update` sin la columna `email`. Un `PUT` simultáneo no puede restaurar el correo anterior.
- **Sí:** `404` para un usuario inactivo. El guard solo revisa el token, que puede seguir vigente tras la desactivación.
- **Sí:** reutilizar el correo del código de SPEC 02 tal cual. Su texto también sirve para este caso.
- **Sí:** el correo anterior queda libre al confirmarse el cambio. Nadie más lo tenía reservado, y retenerlo exigiría otra tabla.

## 8. Riesgos

| Riesgo | Mitigación |
| --- | --- |
| Quien pierde a la vez el acceso a su correo y su contraseña no puede recuperar su usuario. | Aceptado. Un proceso de soporte con prueba de identidad es otra spec. |
| Un intruso con la contraseña puede cambiar el correo, y sus sesiones siguen vivas. | El aviso alerta al dueño. Revocar sesiones y recuperar la contraseña (HU-04) completan la respuesta. |
| Sin limitador, quien tenga un token puede probar contraseñas contra esta ruta. | El costo de bcrypt lo frena. El limitador de peticiones lo cerrará; esta ruta debe entrar en esa spec. |
| Un usuario puede hacer que lleguen códigos a correos ajenos. | Un correo por minuto por usuario, y exige un usuario verificado y su contraseña. |
| El tiempo de respuesta podría diferir entre un correo libre y uno ocupado. | Ambos caminos hacen las mismas consultas y el envío es asíncrono. La diferencia es mínima. |
| Un cliente que hoy manda `email` en `PUT` recibe `422`, aunque no lo cambie. | No hay frontend todavía. Se avisa en el PR. |

## Lo que **no** está en esta spec

- Revocar sesiones.
- Ver o cancelar un correo pendiente.
- Cambio de correo por un admin o soporte.
- Cambio de correo de un usuario sin verificar.
- Aviso al dueño de un correo ya registrado.
- Deshacer el cambio desde el aviso y canal de contacto.
- Limitador de peticiones.

Cada uno, si llega, va en su propia spec.
