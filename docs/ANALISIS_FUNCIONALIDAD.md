# Análisis de estado de Finai

Fecha de revisión: 28 de noviembre de 2026

Este documento resume el estado actual de la plataforma y separa lo que ya funciona de lo que todavía debe resolverse antes de considerarla lista para usuarios reales.

## Resumen ejecutivo

Finai ya tiene una base funcional amplia: autenticación, onboarding, cuentas, movimientos, categorías, dashboard, presupuestos, metas, deudas, recordatorios, movimientos programados, configuración y conexión MCP. El frontend compila y el backend pasa sus pruebas unitarias actuales.

Sin embargo, todavía no la consideraría lista para producción pública. Hay cuatro bloqueadores principales:

1. El Compose de producción no inyecta `ENCRYPTION_KEY`; la API cifrada no puede arrancar correctamente sin ella.
2. La publicación todavía requiere inyectar valores reales para `JWT_SECRET`, `ENCRYPTION_KEY` y CORS; el Compose ya no permite arrancar con los defaults inseguros.
3. El MCP remoto ya tiene un servicio y volumen OAuth definidos en Compose, pero todavía requiere dominio HTTPS, proxy TLS y pruebas de despliegue.
4. No hay pruebas de integración/end-to-end suficientes para validar aislamiento entre usuarios, migraciones de cifrado, OAuth MCP y flujos principales.

La recomendación es publicar primero una beta privada después de corregir los puntos P0 de este documento. Para una publicación pública conviene completar también los puntos P1.

### Cambios P0 aplicados en esta revisión

- Se retiró por completo la funcionalidad de adjuntos de la API, documentación y código.
- Se agregó la migración `000013_remove_attachments` para eliminar la tabla de adjuntos.
- Se agregó `Dockerfile.mcp` y un servicio `mcp` al Compose de producción.
- Se agregó volumen persistente para clientes OAuth del MCP.
- El Compose de producción ahora exige `DATABASE_URL`, `JWT_SECRET`, `ENCRYPTION_KEY`, CORS, `FINAI_API_URL` y `FINAI_PUBLIC_URL`.
- La configuración de la API rechaza secretos de desarrollo y CORS `*` cuando `APP_ENV=production`.
- El MCP rechaza URLs HTTP cuando se ejecuta en producción.

## Lo que ya está implementado

### Plataforma y experiencia de usuario

- Registro e inicio de sesión.
- Recuperación y cambio de contraseña mediante endpoints existentes.
- Onboarding inicial con nombre, correo, moneda, cuentas, categorías, deuda y meta opcionales.
- Dashboard con ingresos, gastos, balance, rendimiento, categorías y movimientos recientes.
- Menú lateral ocultable, avatar y menú de usuario.
- Configuración de moneda y bloqueo local con PIN.
- Cuentas con tipos como efectivo, banco, tarjeta de crédito, ahorro e inversión.
- Protección para no eliminar la cuenta de efectivo del sistema.
- Movimientos con tipos ingreso, gasto e informativo.
- Categorías y creación de categorías desde el flujo de movimiento.
- Importación y exportación de movimientos.
- Calendario y movimientos programados.
- Presupuestos.
- Metas y aportes; ahora el aporte puede representar ahorro reservado o pago/gasto asociado.
- Deudas y pagos.
- Recordatorios.
- Pantalla de configuración del MCP.

### Backend y seguridad ya presentes

- API REST con rutas protegidas por JWT.
- Validación de propiedad de registros mediante usuario autenticado en los repositorios principales.
- Refresh tokens persistidos.
- Limitador global de solicitudes en Fiber.
- AES-256-GCM para saldos de cuentas y campos financieros de movimientos, deudas y metas según la migración aplicada.
- IV aleatorio por cifrado y etiqueta de autenticación incluida en el ciphertext de GCM.
- Migración/backfill idempotente para convertir datos existentes y neutralizar las columnas heredadas.
- Pruebas unitarias del servicio de cifrado.
- MCP local por STDIO.
- MCP remoto por Streamable HTTP con descubrimiento OAuth, registro dinámico, Authorization Code + PKCE S256, access token y refresh token.
- Herramientas MCP para cuentas, categorías, sugerencias, movimientos y reportes.

## Estado funcional por módulo

| Módulo | Estado | Comentario |
| --- | --- | --- |
| Registro/login | Funcional en local | Falta probar recuperación de contraseña con SMTP real. |
| Onboarding | Funcional | Debe probarse con cuentas de cada tipo y usuario nuevo en base limpia. |
| Cuentas | Funcional | Revisar reglas de tarjeta de crédito y saldos iniciales con casos reales. |
| Movimientos | Funcional | Informativo ya está contemplado; falta validar todos los reportes con este tipo. |
| Dashboard | Funcional | Debe validarse la reconciliación entre balances, gastos y aportes a metas. |
| Categorías | Funcional | Falta definir comportamiento cuando se intenta borrar una categoría usada. |
| Metas | Funcional con decisión de producto pendiente | Ahorro reservado y pago/gasto ya se distinguen en UI, pero el modelo de contribución no guarda explícitamente ese tipo. |
| Deudas | Funcional | Falta prueba de consistencia al borrar o editar pagos históricos. |
| Presupuestos | Implementado | Requiere pruebas con meses, monedas y categorías sin movimientos. |
| Recordatorios | Implementado | Requiere validar worker, Redis y notificaciones en producción. |
| Programados | Implementado | Requiere idempotencia y monitoreo para no generar duplicados. |
| Adjuntos | Retirado | Se eliminó la API y la tabla se elimina con la migración `000013`. |
| MCP local | Funcional | Adecuado para OpenCode/Claude Code local con configuración segura. |
| MCP remoto | Prototipo funcional | Falta empaquetado, HTTPS, persistencia y operación de producción. |

## Bloqueadores antes de producción (P0)

### 1. Completar secretos de producción

`docker-compose.prod.yml` no envía `ENCRYPTION_KEY` al contenedor de API. Como el router construye el servicio AES-256-GCM al arrancar, la API debe recibir esta variable explícitamente.

Además, producción tiene valores por defecto peligrosos:

- `JWT_SECRET` usa `local-dev-secret-key-change-in-production` si no se configura.
- `CORS_ALLOWED_ORIGINS` usa `*`.
- Redis no tiene contraseña ni TLS en el Compose mostrado.

Acción requerida:

- Crear un archivo de secretos fuera de Git.
- Generar una clave AES de 32 bytes y respaldarla de forma segura.
- Usar un `JWT_SECRET` aleatorio y largo.
- Definir el dominio exacto del frontend en `CORS_ALLOWED_ORIGINS`.
- No permitir que Compose arranque en producción si falta cualquiera de esos valores.

### 2. Ejecutar el MCP remoto como servicio desplegable

Actualmente el MCP remoto se inicia manualmente con `go run ./cmd/finai-mcp`. Eso sirve para desarrollo, pero no para usuarios externos.

Para producción debe existir un proceso/contendor independiente con:

- URL pública HTTPS estable, por ejemplo `https://mcp.tudominio.com/mcp`.
- Reverse proxy o balanceador que termine TLS.
- Healthcheck y reinicio automático.
- `FINAI_API_URL` apuntando a la API HTTPS pública.
- `FINAI_MCP_PUBLIC_URL` configurado con la URL externa real.
- Persistencia para `FINAI_OAUTH_CLIENTS_FILE` o, preferiblemente, almacenamiento compartido/DB.
- Logs, métricas y límites de solicitudes.

No se debe exponer el MCP remoto por HTTP plano fuera de localhost.

### 3. Validar el flujo OAuth con una sesión real

El flujo actual solicita credenciales en la página de autorización. Debe probarse de extremo a extremo con:

- cliente nuevo;
- PKCE correcto e incorrecto;
- `redirect_uri` no registrado;
- código usado dos veces;
- código expirado;
- refresh token expirado/revocado;
- token de un usuario intentando leer datos de otro.

La respuesta de autorización no debe mostrar secretos ni información financiera. También debe definirse una política de expiración y limpieza de solicitudes/códigos OAuth antiguos.

### 4. Pruebas de seguridad e integración

Actualmente `go test ./...` pasa, pero casi todos los paquetes indican `[no test files]`. Solo existe cobertura real para cifrado.

Antes de publicar se necesitan como mínimo pruebas automatizadas para:

- registro, login, refresh y logout;
- aislamiento entre dos usuarios;
- CRUD de cuentas y movimientos;
- migración de datos cifrados;
- rechazo de datos sin JWT;
- rechazo de token vencido;
- MCP sin bearer token;
- MCP con token de otro usuario;
- OAuth PKCE completo;
- movimientos informativos excluidos de ingresos/gastos/balance;
- generación de movimientos programados sin duplicados.

## Riesgos importantes (P1)

### Cifrado y recuperación

- La pérdida de `ENCRYPTION_KEY` vuelve ilegibles los datos cifrados. Debe existir un procedimiento probado de backup y restore.
- El backup de PostgreSQL y el backup de la clave deben coordinarse; restaurar solo la base de datos no es suficiente.
- Hay que documentar quién puede recuperar la clave y hacer un simulacro antes de almacenar datos reales.
- Debe confirmarse que todos los campos financieros que se consideran sensibles están cubiertos por cifrado, no solo los que aparecen en la migración actual.

### Consistencia de metas

La UI diferencia “Ahorro reservado” de “Pago / gasto”, pero `goal_contributions` todavía no tiene un campo de tipo explícito. Hoy el ahorro reservado no crea una transacción de gasto, mientras que el pago sí.

Para reportes históricos y MCP sería mejor agregar un campo persistente, por ejemplo `kind = saving|expense`, y devolverlo en la API. Sin ese campo, el backend no puede distinguir con precisión ambos casos después de recargar o consultar desde otro cliente.

### Balance y transferencias

Debe definirse formalmente cómo se representa el dinero apartado:

- Si solo se registra el progreso de la meta, no cambia el saldo de una cuenta.
- Si se mueve a una cuenta de ahorro, debe registrarse como transferencia entre cuentas.
- Si se paga a un tercero, debe ser gasto.

Esta decisión debe ser la misma en frontend, API, reportes y herramientas MCP.

### Configuración de frontend

El frontend usa `VITE_API_BASE_URL` y por defecto apunta a `http://localhost:8080/api/v1`. Para producción hay que construirlo con la URL HTTPS real de la API y comprobar que el dominio está permitido por CORS.

### Correos y workers

La recuperación de contraseña y las notificaciones dependen de SMTP y Redis. En producción hay que probar credenciales SMTP, SPF/DKIM/DMARC, conexión Redis, reinicios y reintentos del worker.

### Observabilidad y operación

Faltan decisiones operativas explícitas para:

- logs centralizados sin datos financieros descifrados;
- alertas por errores 5xx, fallos de migración y Redis caído;
- backups automáticos de PostgreSQL;
- política de retención;
- monitoreo de salud de API, frontend y MCP;
- procedimiento de rollback.

## Pendientes de calidad de frontend

`npm run build` compila correctamente. `npm run lint` termina sin errores, pero reporta advertencias de hooks y efectos en varios componentes. No son bloqueadores de compilación, pero deben corregirse gradualmente para evitar estados obsoletos o cargas duplicadas.

También faltan pruebas de navegador para validar:

- responsive en móvil y desktop;
- onboarding completo;
- creación de categoría desde un movimiento;
- creación de aporte de ahorro y de pago;
- bloqueo/desbloqueo por PIN;
- expiración de sesión;
- autorización MCP en navegador.

## Plan recomendado para publicar

### Fase 1: beta privada

1. Configurar `ENCRYPTION_KEY`, `JWT_SECRET`, CORS y DATABASE_URL reales.
2. Añadir `ENCRYPTION_KEY` al Compose de producción y eliminar defaults inseguros.
3. Aplicar migraciones en una base de staging y verificar que los ciphertext quedan opacos.
4. Ejecutar pruebas de aislamiento entre usuarios.
5. Construir y desplegar frontend con `VITE_API_BASE_URL` HTTPS.
6. Probar login, onboarding, movimientos, cuentas, metas, deudas y reportes con datos de prueba.

### Fase 2: MCP remoto

1. Desplegar `finai-mcp` como servicio separado.
2. Publicarlo detrás de HTTPS.
3. Configurar persistencia de clientes OAuth.
4. Probar OpenCode y Claude Code con la URL pública.
5. Verificar compatibilidad real de Meta Muse y ChatGPT según sus versiones disponibles; no asumir soporte remoto si el cliente no ofrece OAuth/MCP remoto.

### Fase 3: lanzamiento público

1. Agregar pruebas de integración y E2E al CI.
2. Configurar backups y simulacro de recuperación con la clave de cifrado.
3. Configurar observabilidad y alertas.
4. Revisar privacidad, términos, borrado de cuenta y exportación de datos.
5. Hacer una revisión de seguridad externa antes de aceptar información financiera real.

## Comandos verificados durante esta revisión

Backend:

```bash
go test ./...
```

Resultado: correcto. La mayoría de paquetes todavía no tiene pruebas propias; el servicio de cifrado sí tiene pruebas.

Frontend:

```bash
npm run build
npm run lint
```

Resultado: el build es correcto. El lint es correcto con advertencias no bloqueantes de hooks/efectos.

## Conclusión

La plataforma ya está suficientemente avanzada para una beta privada controlada y para seguir validando producto. No está todavía lista para una publicación pública de producción sin corregir secretos, cifrado en Compose, MCP remoto y pruebas de integración.

El orden correcto es cerrar primero los P0 de despliegue y seguridad, después probar flujos completos con dos usuarios aislados y finalmente publicar el MCP remoto. La funcionalidad de movimientos positivos, negativos e informativos ya está encaminada; conviene consolidarla también en el modelo persistente de aportes a metas antes de depender de esos datos para reportes o asistentes de IA.
