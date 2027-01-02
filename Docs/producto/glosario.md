# Glosario del dominio — Finanzas-Go

> Fase F0 del [roadmap](../roadmap.html). Estado: **aprobado** · 2026-11-14 · **cambios propuestos** el 2027-01-02

Un solo significado por término. Specs, código, interfaz y conversaciones con la IA usan estas palabras con este sentido. Si un término nuevo aparece en una spec, se agrega aquí primero.

La columna **En la interfaz** indica cómo se le muestra al usuario cuando el término técnico no es natural.

## Personas

| Término | Definición | En la interfaz |
|---|---|---|
| **Usuario** | Persona registrada que gestiona sus propias finanzas. Es dueña de todos sus datos. | — |
| **Administrador** | Persona que opera la plataforma. Puede gestionar usuarios (por ejemplo, desactivarlos), pero no ve sus datos financieros. | — |
| **Visitante** | Persona que aún no tiene cuenta o no ha iniciado sesión. | — |

## Identidad

| Término | Definición | En la interfaz |
|---|---|---|
| **Código de verificación** | Número de 6 dígitos de un solo uso que la app envía al correo del usuario para comprobar que el correo es suyo o para recuperar el acceso cuando olvidó su contraseña. Vence a los 15 minutos y admite 5 intentos. Pedir uno nuevo invalida el anterior del mismo propósito. Es una credencial: nunca se guarda en claro. | "Código" |
| **Correo pendiente** | Correo nuevo que el usuario pidió usar y todavía no confirma con un código de verificación. Mientras tanto, su correo sigue siendo el anterior. | — |
| **Sesión** | Acceso abierto de un usuario en un dispositivo. Empieza cuando entra y termina cuando la cierra o vence: a los 7 días sin uso, o a los 30 días de haber entrado. Un usuario puede tener varias a la vez. | "Sesión" |
| **Tope de intentos** | Cantidad máxima de veces que se puede intentar una acción (entrar, registrarse, pedir o confirmar un código) durante una ventana de tiempo. Al llegar al tope hay que esperar a que termine la ventana. | "Demasiados intentos" |

## Dinero y monedas

| Término | Definición | En la interfaz |
|---|---|---|
| **Moneda** | Unidad monetaria identificada por su código ISO 4217. Por ahora se admiten COP, USD y EUR. | — |
| **Moneda principal** | Moneda que el usuario elige para ver totales consolidados. Por defecto, COP. | "Mi moneda" |
| **Monto** | Cantidad de dinero en una moneda específica. Un monto sin moneda no existe. | — |
| **Tasa de cambio** | Cuántas unidades de la moneda principal equivalen a una unidad de otra moneda en una fecha dada. La app toma una tasa diaria de una fuente pública y el usuario puede ajustarla. Solo se usa para consolidar; nunca cambia los montos registrados. | — |
| **Tasa ajustada** | Tasa de cambio que el usuario corrigió a mano para una fecha; reemplaza a la automática en sus totales. | — |

## Productos

| Término | Definición | En la interfaz |
|---|---|---|
| **Producto** | Lugar donde el usuario tiene dinero o una deuda. Tiene nombre, tipo, moneda y saldo. | "Mis productos" |
| **Tipo de producto** | Clasificación de un producto. De ahorro: efectivo, cuenta de ahorros, cuenta corriente, billetera digital, inversión, ahorro programado y Me deben. De crédito: tarjeta de crédito, préstamo y Debo. | — |
| **Producto de ahorro** | Producto cuyo saldo es dinero que el usuario tiene. | "Lo que tengo" |
| **Producto de crédito** | Producto cuyo saldo es dinero que el usuario debe. | "Lo que debo" |
| **Inversión** | Producto de ahorro cuyo valor puede subir o bajar sin que el usuario mueva dinero: fondos, fiducias, acciones. Las ganancias se registran como ingreso. | — |
| **Ahorro programado** | Producto de ahorro con un destino, o que no se puede usar de inmediato: ahorro para vivienda, cesantías. | — |
| **Préstamo** | Producto de crédito por dinero recibido que se devuelve con el tiempo. | — |
| **Me deben** | Producto de ahorro con lo que otras personas le deben al usuario. | "Me deben" |
| **Debo** | Producto de crédito con lo que el usuario les debe a otras personas. | "Debo" |
| **Persona** | Alguien que le debe al usuario o a quien él le debe. Solo nombre y una nota opcional; no es un usuario de la app. | — |
| **Entidad** | Banco u organización a la que pertenece un producto. | — |
| **Saldo inicial** | Saldo del producto en la fecha en que el usuario empieza a registrarlo. Punto de partida del saldo; no es un ingreso. | — |
| **Saldo** | Saldo inicial más lo que entró y menos lo que salió en los movimientos vigentes. Siempre en la moneda del producto. | — |
| **Cupo** | Monto máximo que el banco permite deber en una tarjeta de crédito. | — |
| **Cupo disponible** | Cupo menos la deuda de la tarjeta. No es dinero del usuario ni cuenta en su patrimonio. | — |
| **Tasa EA** | Tasa de interés efectiva anual de un producto de crédito. Informativa: la app no calcula intereses en el MVP. | — |
| **Fecha de corte** | Día del mes en que el banco cierra el periodo de la tarjeta y calcula lo que hay que pagar. | — |
| **Fecha límite de pago** | Último día para pagar lo facturado al corte sin cargos de mora. | — |
| **Cuotas** | Número de pagos mensuales en que se divide una compra con tarjeta. Por defecto, una. | — |
| **Comprometido** | Suma de las cuotas que faltan por facturar. | "Te falta por pagar" |
| **Saldo a pagar del periodo** | Las cuotas que entran en el último corte, más otros cargos, menos lo que ya se pagó. | "Lo que debo pagar" |
| **Producto archivado** | Producto que ya no se usa. Conserva su historial y sigue contando en reportes pasados, pero no aparece para registrar movimientos nuevos. | — |
| **Patrimonio** | Lo que el usuario tiene en productos de ahorro menos lo que debe en productos de crédito, convertido a la moneda principal. | "Mi patrimonio" o "Total" |

## Movimientos

| Término | Definición | En la interfaz |
|---|---|---|
| **Movimiento** | Registro de dinero que entra, sale o se traslada. Tiene valor, fecha (hoy o anterior; en el MVP no hay fechas futuras), producto, descripción opcional y, si aplica, categoría. Es el dato central de la app. | — |
| **Ingreso** | Movimiento que aumenta el dinero del usuario desde fuera (salario, rendimientos). Lleva categoría de ingreso. | — |
| **Gasto** | Movimiento que disminuye el dinero del usuario hacia fuera (compra, servicio, dinero enviado a otra persona). Lleva categoría de gasto. Una compra con tarjeta de crédito es un gasto en la tarjeta. | — |
| **Devolución** | Dinero de un gasto que regresa, como una compra devuelta a la tienda. Lleva la categoría del gasto y lo resta; no es un ingreso. | — |
| **Traslado** | Movimiento de dinero entre dos productos del mismo usuario. No es ingreso ni gasto. Si los productos tienen monedas distintas, registra el valor que sale y el que entra; la tasa queda implícita. | — |
| **Aporte** | Traslado con una categoría de aporte, para ahorrar o abonar a un préstamo. Cuenta en el presupuesto, pero no es un gasto. | — |
| **Pago de tarjeta** | Traslado desde un producto de ahorro hacia una tarjeta de crédito. Reduce la deuda y no lleva categoría: el gasto ya se contó al usar la tarjeta. | — |
| **Gasto compartido** | Pago que cubre la parte del usuario y la de otras personas. Solo su parte es un gasto; lo demás queda en Me deben. | "Pagué por varios" |
| **Corrección** | Cambio a un movimiento existente, sin importar su antigüedad. Queda registro de qué cambió y cuándo. | "Editar" |
| **Anulación** | Marcar un movimiento como no válido. Deja de afectar saldos y reportes, pero no se borra. | "Anular" |
| **Movimiento recurrente** | Plantilla que genera movimientos con una periodicidad (mensual, quincenal…). Posterior al MVP. | — |

## Categorías

| Término | Definición | En la interfaz |
|---|---|---|
| **Categoría** | Clasificación de un movimiento según su propósito (Mercado, Transporte, Salario). | — |
| **Naturaleza** | Dónde se puede usar una categoría: ingreso, gasto o aporte. Cada categoría tiene una sola. | — |
| **Categoría predeterminada** | Categoría que la app crea para cada usuario nuevo. El usuario puede renombrarla o archivarla. | — |
| **Categoría propia** | Categoría creada por el usuario. | — |
| **Subcategoría** | Categoría dentro de otra. Posterior al MVP. | — |

## Consulta y planeación

| Término | Definición | En la interfaz |
|---|---|---|
| **Periodo** | Rango de fechas para agrupar movimientos. En el MVP, el mes calendario. | — |
| **Resumen mensual** | Total de ingresos, total de gastos, diferencia y gasto por categoría de un periodo, en la moneda principal. | "Mi mes" |
| **Presupuesto** | Monto que el usuario planea para una categoría de gasto o de aporte en un mes. Puede valer desde un mes en adelante o solo para ese mes. | — |
| **Ejecutado** | Lo que ya se usó de un presupuesto en el mes: los gastos de la categoría menos sus devoluciones, o los aportes. | "Llevas" |
| **Meta de ahorro** | Monto objetivo con fecha límite opcional que el usuario quiere reunir. Posterior al MVP (v1.2). | "Meta" |
| **Aporte a una meta** | Monto que el usuario asigna a una meta de ahorro. Posterior al MVP (v1.2). | — |

## Términos que no usamos

| No usar | Usar | Motivo |
|---|---|---|
| Cuenta (donde hay dinero) | Producto | Una fiducia o un préstamo no son cuentas, y se confunde con la cuenta de usuario. Sí se usa en "cuenta de ahorros" y "cuenta corriente", que son tipos de producto. |
| Transferencia (entre productos propios) | Traslado | En Colombia también es enviarle dinero a otra persona, y eso es un gasto. |
| Egreso | Gasto | Es la palabra que usa la gente. |
| Transacción | Movimiento | "Transacción" se confunde con transacción de base de datos. |
| Débito / crédito (contables) | Gasto / ingreso, o "sale" / "entra" | El usuario no es contador; y "crédito" choca con "tarjeta de crédito". |
| Balance | Saldo o patrimonio | Ambiguo. |
| Borrar movimiento | Anular movimiento | Los movimientos no se borran; se anulan. |
