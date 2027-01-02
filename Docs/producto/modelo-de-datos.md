# Modelo de datos — Finanzas-Go

> Estado: **propuesto** · 2027-01-02
> Términos según el [glosario](glosario.md). Qué entra al MVP, en [alcance.md](alcance.md).

Este documento describe cómo se organiza el dinero del usuario. Es la base de las specs del núcleo financiero. Cada spec define sus columnas exactas y su migración. Si una spec necesita cambiar algo de aquí, actualiza este documento en el mismo PR.

Todos los ejemplos son ficticios.

## 1. Vista general

```mermaid
erDiagram
    users ||--o{ products : tiene
    users ||--o{ categories : tiene
    users ||--o{ people : registra
    categories ||--o{ budgets : "se planea en"
    products |o--o{ movements : "de donde sale"
    products |o--o{ movements : "a donde entra"
    categories |o--o{ movements : clasifica
    people |o--o{ movements : "debe o presta"
    movements ||--o{ movement_changes : "deja historial"
```

| Tabla | Qué guarda |
|---|---|
| `products` | Dónde tiene dinero el usuario, o a quién le debe |
| `categories` | Para qué fue el dinero |
| `budgets` | Cuánto planea el usuario para una categoría en un mes |
| `people` | Quién le debe al usuario, o a quién le debe él |
| `movements` | Cada entrada, salida o traslado de dinero |
| `movement_changes` | Cómo era un movimiento antes de corregirlo o anularlo |

Las tasas de cambio (HU-24) tendrán sus propias tablas, que define su spec.

## 2. Productos

| Campo | Notas |
|---|---|
| Nombre | Texto libre |
| Tipo | Ver la tabla de tipos |
| Entidad | Opcional: el banco u organización |
| Emoji y color | Opcionales. Subir una imagen queda para después |
| Moneda | No cambia si el producto ya tiene movimientos |
| Saldo inicial y su fecha | Con qué empieza y desde cuándo |
| Cupo | Solo tarjeta de crédito, opcional |
| Día de corte y día de pago | Solo tarjeta de crédito, opcionales |
| Tasa EA | Solo crédito, opcional e informativa: la app no calcula intereses |
| Archivado | Fecha, si ya no se usa |

### Tipos

La clase se deduce del tipo; no se guarda aparte.

| Clase | En la interfaz | Tipos |
|---|---|---|
| **Ahorro** | "Lo que tengo" | Efectivo, cuenta de ahorros, cuenta corriente, billetera digital, inversión, ahorro programado, **Me deben** |
| **Crédito** | "Lo que debo" | Tarjeta de crédito, préstamo, **Debo** |

- **Inversión:** fondos, fiducias, acciones o criptomonedas, registradas por su valor en una moneda admitida.
- **Ahorro programado:** dinero con un destino o que no se puede usar de inmediato, como el ahorro para vivienda o las cesantías.
- **Me deben** y **Debo:** lo pendiente con otras personas. Ver la sección 6.

### Saldo

> **Saldo = saldo inicial + lo que entró − lo que salió**, contando solo los movimientos vigentes.

- El saldo **se calcula; no se guarda**. Un total guardado puede desajustarse.
- El saldo de un producto de crédito es **negativo** mientras haya deuda. Así la misma regla sirve para todos, y el patrimonio es la suma de los saldos. La interfaz muestra la deuda en positivo.
- El **cupo disponible** nunca es un saldo: es dinero del banco. No se suma al patrimonio.

Ejemplo: una tarjeta con cupo de 5.000.000 y deuda de 1.200.000 tiene saldo −1.200.000 y cupo disponible de 3.800.000.

## 3. Movimientos

| Campo | Notas |
|---|---|
| Fecha | Hoy o anterior, en la zona horaria del usuario. Nunca antes de la fecha del saldo inicial de sus productos |
| Descripción | Opcional |
| De producto | De dónde sale el dinero |
| A producto | A dónde entra |
| Valor que sale y valor que entra | Iguales, salvo en traslados entre monedas distintas |
| Categoría | Ver la sección 4 |
| Persona | Solo en movimientos de *Me deben* y *Debo* |
| Cuotas | Solo en compras con tarjeta; 1 si no se indica |
| Grupo | Une los movimientos que el usuario registró como uno solo |
| Anulado | Fecha, si se anuló |

### Tipo

El tipo **no se guarda**: se deduce de los productos, así que no puede contradecirlos.

| De producto | A producto | Tipo |
|---|---|---|
| Sí | — | **Gasto** |
| — | Sí | **Ingreso**, o **devolución** si la categoría es de gasto |
| Sí | Sí | **Traslado** |

Al menos uno de los dos es obligatorio, y no pueden ser el mismo.

### Casos comunes

| Caso | De | A | Categoría |
|---|---|---|---|
| Salario | — | Ahorros | Salario |
| Mercado con débito | Ahorros | — | Mercado |
| Mercado con tarjeta | Tarjeta | — | Mercado |
| Pago de la tarjeta | Ahorros | Tarjeta | Ninguna: la compra ya contó |
| Retiro de efectivo | Ahorros | Efectivo | Ninguna |
| Ahorro para vivienda | Ahorros | Ahorro programado | Aporte |
| Abono a un préstamo | Ahorros | Préstamo | Aporte |
| Intereses de un préstamo o tarjeta | Préstamo o tarjeta | — | Deudas e intereses |
| Desembolso de un préstamo | Préstamo | Ahorros | Ninguna |
| Ganancia de un fondo | — | Inversión | Rendimientos |
| Pérdida de un fondo | Inversión | — | Pérdidas de inversión |
| Una tienda devuelve una compra | — | Ahorros | La misma de la compra: resta del gasto |

## 4. Categorías

Cada categoría tiene nombre, emoji opcional y una **naturaleza**, que define dónde se puede usar:

| Naturaleza | Se usa en | Ejemplos |
|---|---|---|
| **Ingreso** | Ingresos | Salario, Rendimientos |
| **Gasto** | Gastos y devoluciones | Mercado, Transporte |
| **Aporte** | Traslados para ahorrar o abonar a un préstamo | Ahorro para vivienda |

- Un ingreso o un gasto **siempre** lleva categoría.
- Un traslado puede llevar una de aporte. **Pagar una tarjeta nunca lleva categoría**: contaría dos veces la misma compra.
- La naturaleza no cambia si la categoría ya tiene movimientos.
- Una categoría usada se archiva; no se borra.

## 5. Presupuesto

La categoría dice *para qué*; el presupuesto dice *cuánto* en un mes. Van separados para comparar meses sin repetir la categoría.

| Campo | Notas |
|---|---|
| Categoría | De gasto o de aporte |
| Mes | Desde cuándo, o cuál mes |
| Monto | En la moneda principal del momento, que se guarda con él |
| Alcance | **Desde este mes en adelante**, o **solo este mes** |

Para un mes vale el monto de *solo este mes*. Si no hay, vale el más reciente de *en adelante*.

Ejemplo: Mercado tiene 800.000 desde enero y 1.500.000 solo en diciembre. En noviembre valen 800.000, en diciembre 1.500.000 y en el enero siguiente otra vez 800.000.

**Ejecutado** = gastos de la categoría en el mes, menos sus devoluciones. En una categoría de aporte, los traslados que la llevan. Es un valor calculado.

## 6. Gastos compartidos y personas

Una cena de 200.000 entre cuatro, que paga el usuario. Su parte es 50.000:

| Momento | De | A | Valor | Categoría | Persona |
|---|---|---|---|---|---|
| Paga: su parte | Ahorros | — | 50.000 | Restaurantes | — |
| Paga: lo de Luz | Ahorros | Me deben | 50.000 | — | Luz |
| Paga: lo de Juan | Ahorros | Me deben | 50.000 | — | Juan |
| Paga: lo de Sara | Ahorros | Me deben | 50.000 | — | Sara |
| Luz le paga | Me deben | Ahorros | 50.000 | — | Luz |
| Juan no va a pagar | Me deben | — | 50.000 | Restaurantes | Juan |

- El gasto es la parte propia desde el primer día, y los ingresos no se inflan.
- El usuario lo registra **una vez**: cuánto pagó y cuánto le corresponde a cada quien. La app crea los cuatro primeros movimientos con el mismo **grupo**, y los corrige o anula juntos.
- Si paga otra persona, el usuario registra su parte como gasto desde **Debo**, con esa persona.
- La app crea *Me deben* y *Debo* la primera vez que hacen falta, uno por moneda.

**Persona** tiene nombre y una nota opcional. Su saldo es lo pendiente en *Me deben* y *Debo*. Sin teléfono, correo ni documento: son datos de alguien que no usa la app ni autorizó guardarlos.

## 7. Compras a cuotas

- La compra se registra completa, con su número de cuotas.
- **El presupuesto cuenta el total en el mes de la compra.** Mostrar solo la cuota haría ver barata una compra que no lo es.
- **El saldo a pagar del periodo** suma solo la cuota de ese corte, no toda la compra.
- La app muestra lo **comprometido**: las cuotas que faltan. Una compra de 1.200.000 a 12 cuotas, después de la primera, deja 1.100.000.
- Los intereses se registran a mano como gasto.

## 8. Reglas que valen para todo

1. **Montos exactos.** Enteros en centavos (`bigint`), también en pesos. Nunca `float`. Siempre con moneda: la del producto.
2. **Todo es de un usuario.** La base impide relacionar filas de usuarios distintos, además del control en la aplicación (A2). Un administrador no ve estos datos.
3. **Los movimientos no se borran.** Se corrigen o se anulan, y queda cómo estaban antes (A12).
4. **Los totales se calculan**: saldo, patrimonio, ejecutado, cupo disponible y lo que debe cada persona.

## 9. Por definir en su spec

| Tema | Se decide en |
|---|---|
| Qué cuotas vienen ya incluidas en la deuda inicial de una tarjeta | Tarjeta de crédito |
| En qué cuota va el residuo cuando la división no es exacta | Tarjeta de crédito |
| Con qué tasa cuenta en el presupuesto un gasto en otra moneda | Presupuesto |
| Si los rendimientos se muestran aparte en el resumen del mes | Resumen del mes |

## 10. Decisiones

**Confirmadas por la persona (2027-01-02):**

- **Sí:** *producto* en vez de *cuenta*. Una fiducia o un préstamo no son cuentas.
- **Sí:** *traslado* para mover dinero entre productos propios. "Transferencia" se confunde con enviarle dinero a otra persona, que es un gasto.
- **Sí:** una sola tabla de movimientos con *de producto* y *a producto*.
- **Sí:** categorías de las tres naturalezas en una sola tabla.
- **Sí:** presupuesto en el MVP, mensual, con monto fijo o de un solo mes.
- **Sí:** préstamos en el MVP, sin calcular intereses. La tasa EA es informativa.
- **Sí:** las ganancias de una inversión se registran a mano como ingreso.
- **Sí:** *Me deben* y *Debo*, con la persona.
- **Sí:** cuotas desde el MVP, aunque quien creó la app no las use. La mayoría sí.

**Propuestas aquí (revisar al aprobar):**

- **Sí:** tabla de personas en vez de texto libre en cada movimiento. Con texto, "Andrés" y "Andres" serían dos deudores.
- **Sí:** *gasto* y no *egreso*, como ya dice el glosario. Es la palabra que usa la gente.
- **Sí:** el saldo inicial lleva fecha. Un gasto anterior ya está incluido en él y se restaría dos veces.
- **No:** guardar el tipo de movimiento. Podría contradecir los productos.
- **No:** guardar el cupo disponible como saldo de la tarjeta. Cambiar el cupo alteraría la deuda, y el patrimonio sumaría dinero del banco.
- **No:** copiar el presupuesto cada mes. Llenaría la tabla de filas repetidas y complicaría cambiar el monto hacia adelante.
