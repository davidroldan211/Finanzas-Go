package attempts

import "time"

// Política de topes (SPEC 05). Son reglas de producto, no configuración:
// cambiarlas es una decisión que pasa por una spec.
//
// Los topes por IP son altos a propósito: en Colombia muchos usuarios de
// datos móviles comparten IP con su operador.
var (
	// Login: solo cuentan los fallos. El tope bajo es por correo e IP, así
	// que quien ataca se bloquea a sí mismo y no al dueño; el del correo
	// solo lo alcanza un ataque desde muchas IPs. Recuperar la contraseña
	// reinicia esos dos para el correo, no el de la IP (SPEC 06).
	LoginEmailIP = Rule{Name: "login.email_ip", Max: 5, Window: 15 * time.Minute}
	LoginEmail   = Rule{Name: "login.email", Max: 50, Window: time.Hour}
	LoginIP      = Rule{Name: "login.ip", Max: 100, Window: 15 * time.Minute}

	// Registro: cuenta todo registro con datos válidos.
	RegisterIP = Rule{Name: "register.ip", Max: 20, Window: time.Hour}

	// Contraseña actual, al pedir un cambio de correo: solo los fallos.
	PasswordUser = Rule{Name: "password.user", Max: 5, Window: 15 * time.Minute}

	// Pedir un código: cuentan todos, porque cada uno puede enviar un
	// correo. La cuenta es el correo (reenvío y recuperación de contraseña,
	// que comparten cupo) o el usuario (cambio de correo); la IP se comparte
	// entre todos.
	CodeRequestAccount = Rule{Name: "code_request.account", Max: 5, Window: time.Hour}
	CodeRequestIP      = Rule{Name: "code_request.ip", Max: 20, Window: time.Hour}

	// Confirmar un código: solo los incorrectos, además de los 5 intentos
	// que admite cada código (SPEC 02). La cuenta es el correo (verificación
	// y recuperación de contraseña, que comparten cupo) o el usuario (cambio
	// de correo).
	CodeConfirmAccount = Rule{Name: "code_confirm.account", Max: 15, Window: time.Hour}
	CodeConfirmIP      = Rule{Name: "code_confirm.ip", Max: 100, Window: 15 * time.Minute}
)
