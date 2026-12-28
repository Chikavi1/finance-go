# Observabilidad

## Arquitectura

La API usa el SDK oficial de OpenTelemetry con exportadores OTLP/gRPC para
trazas y metricas. El middleware de Fiber crea spans de servidor y propaga
W3C Trace Context a traves de `c.UserContext()` hasta los servicios y pgx.
El middleware de autenticacion agrega el UUID del usuario ya validado. No
hay organizacion ni tenant en el modelo de autenticacion actual.

La integracion de Fiber se implementa en el proyecto: la version examinada de
`otelfiber` captura URL completas, consultas y datos de autenticacion que no
queremos exportar. No se usa simultaneamente con ese middleware. El transporte
HTTP reutilizable basado en `otelhttp` oculta rutas, consultas y errores, pero
actualmente no hay un cliente de almacenamiento conectado a la API. SMTP tiene
un span local; SMTP no propaga W3C Trace Context.

Zap escribe logs JSON a stdout, con `service.name`, `service.version` y
`deployment.environment`. `logger.ForContext(ctx)` agrega `trace_id`, `span_id`,
`request_id` y `user.id` cuando existen. El log de peticion usa esa funcion y
registra la ruta normalizada, no la URL real. La API fuerza JSON; su `LOG_FORMAT`
no modifica este comportamiento. Para logs adicionales dentro de un servicio,
usar `logger.ForContext(ctx)` en lugar de `logger.Get()`.

Cuando `OTEL_LOGS_ENABLED=true`, la API tambien envia los logs mediante OTLP/HTTP
al Collector externo, usando el mismo recurso que las trazas, incluido `project`.
La salida a stdout se conserva para `docker logs`. No recoger tambien ese stdout
para enviarlo al mismo destino sin deduplicacion. La cola OTLP es limitada y no
persiste: una interrupcion prolongada puede causar perdida de logs.

## Configuracion

La instrumentacion esta instalada pero la exportacion de trazas, metricas y logs
esta desactivada por defecto para no cambiar el despliegue existente. Configurar
el Collector antes de activarla en `.env.prod`. Nunca guardar secretos en
atributos de recursos.

| Variable | Predeterminado | Funcion |
| --- | --- | --- |
| `OTEL_SERVICE_NAME` | `finances-api` | Nombre del servicio. |
| `OTEL_SERVICE_NAMESPACE` | `finances` | Espacio de nombres. |
| `OTEL_SERVICE_VERSION` | `unknown` | Version del despliegue. |
| `APP_ENV` | `development` | Valor predeterminado de `deployment.environment`. |
| `OTEL_RESOURCE_ATTRIBUTES` | vacio | Pares `clave=valor` separados por comas; acepta valores codificados como URL. Sobrescriben los atributos predeterminados. |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `localhost:4317` | Host y puerto del Collector, sin esquema. |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc` | Solo se admite gRPC. |
| `OTEL_EXPORTER_OTLP_INSECURE` | `false` | `true` desactiva TLS; usar solo cuando este justificado por la red. |
| `OTEL_EXPORTER_OTLP_TIMEOUT` | `10000` | Timeout de exportacion en milisegundos. |
| `OTEL_TRACES_ENABLED` | `false` | Activa el proveedor y exportador de trazas. |
| `OTEL_METRICS_ENABLED` | `false` | Activa metricas OTLP y del runtime de Go. |
| `OTEL_LOGS_ENABLED` | `false` | Envia tambien los logs al Collector por OTLP/HTTP. |
| `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` | `http://localhost:4318/v1/logs` | URL completa OTLP/HTTP para logs. |
| `OTEL_TRACES_SAMPLER` | `parentbased_traceidratio` | Admite `always_on`, `always_off`, `traceidratio`, `parentbased_traceidratio`, `parentbased_always_on`, `parentbased_always_off`. |
| `OTEL_TRACES_SAMPLER_ARG` | `0.1` | Proporcion entre 0 y 1 para los samplers de proporcion. |
| `OTEL_METRICS_EXPORT_INTERVAL` | `60000` | Intervalo de exportacion en milisegundos. |
| `OTEL_BSP_SCHEDULE_DELAY` | `5000` | Intervalo del lote de spans en milisegundos. |
| `OTEL_BSP_MAX_QUEUE_SIZE` | `2048` | Maximo de spans pendientes. |
| `OTEL_BSP_MAX_EXPORT_BATCH_SIZE` | `512` | Maximo de spans por lote; no puede superar la cola. |

Ejemplo para un Collector accesible mediante DNS en una red privada Docker:

```dotenv
OTEL_TRACES_ENABLED=true
OTEL_METRICS_ENABLED=true
OTEL_LOGS_ENABLED=true
OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://otel-collector:4318/v1/logs
OTEL_RESOURCE_ATTRIBUTES=project=finai
OTEL_EXPORTER_OTLP_ENDPOINT=otel-collector:4317
OTEL_EXPORTER_OTLP_PROTOCOL=grpc
OTEL_EXPORTER_OTLP_INSECURE=false
OTEL_TRACES_SAMPLER=parentbased_traceidratio
OTEL_TRACES_SAMPLER_ARG=0.1
```

Con TLS activo, el certificado del Collector debe ser confiable y coincidir con
el nombre configurado. Si la instalacion usa gRPC sin TLS dentro de una red
privada confiable, configurar explicitamente `OTEL_EXPORTER_OTLP_INSECURE=true`.
La red privada por si sola no cifra el trafico.

El Collector se administra por separado. El Compose de produccion ya conecta la
API a la red externa `observability`. En otros entornos, como ejemplo, un archivo
Compose adicional puede unir la API a una red existente:

```yaml
services:
  api:
    networks:
      default: {}
      observability: {}
networks:
  observability:
    external: true
    name: observability_net
```

La red y el Collector deben existir, estar conectados y permitir OTLP/gRPC para
trazas y metricas, y OTLP/HTTP para logs, por los puertos configurados. Aplicar el archivo adicional con `docker compose -f
docker-compose.prod.yml -f <archivo-adicional> up -d --build`. No publicar el
puerto del Collector a Internet solo para conectar la API.

## Trazas, logs y errores

Ejemplo ilustrativo de stdout:

```json
{"timestamp":"2026-12-19T10:30:00Z","level":"info","message":"request completed","service.name":"finances-api","service.version":"1.0.0","deployment.environment":"production","trace_id":"4bf92f3577b34da6a3ce929d0e0e4736","span_id":"00f067aa0ba902b7","request_id":"a3fa87c6-5673-42de-9f4d-6a8ee70a8f3d","user.id":"243a24e0-7456-44fb-bca5-43d851610138","http.request.method":"POST","url.path":"/api/v1/transactions/","http.response.status_code":201,"duration":"18ms"}
```

Buscar el `trace_id` del log en el backend de trazas y el atributo `user.id`
para identificar al usuario autenticado. Una traza representativa es:

```text
POST /api/v1/transactions/
  transaction.create
    postgresql INSERT
```

El muestreo puede descartar una traza aunque su ID aparezca en el log. El
sampler `parentbased` respeta la decision del padre remoto. Los errores HTTP 5xx,
errores de PostgreSQL y fallos inesperados de operaciones tienen status de
span `Error` y un `error.type` generico; los errores esperados de negocio no
se convierten automaticamente en fallos de infraestructura. Se emite un solo
log por peticion; los spans relacionados pueden reflejar el mismo fallo en
distintos niveles.

Cuando una validacion falla, la traza HTTP y el log de la peticion incluyen
`failure.reason=validation_failed` y `validation.failures`, por ejemplo
`["email:email", "password:min=8"]`. Se registran solo los nombres de campos,
las reglas y, para reglas numericas, sus limites; nunca los valores enviados.
Un cuerpo que no se puede interpretar produce `failure.reason=invalid_request_body`.
La respuesta de validacion tambien omite los valores rechazados. Estos detalles
solo estan disponibles para peticiones posteriores al despliegue. La entrega de
logs depende del exportador OTLP y del Collector externo; una traza presente
no demuestra que los logs esten llegando.

La instrumentacion no captura cuerpos, cookies, cabeceras, JWT, parametros de
consulta, SQL, argumentos SQL, correos ni contenido de recordatorios. Las
rutas y nombres de operacion son de cardinalidad limitada. Los IDs no son
etiquetas de metricas. Solo se acepta como ID de peticion entrante un UUID;
en otro caso se genera uno nuevo y se devuelve en `X-Request-ID`. Se excluyen
`/health`, `/api/v1/health` y `/metrics`. Solo se propaga Trace Context:
Baggage no se habilita por defecto porque podria contener datos sensibles.

## Eventos de movimientos y recordatorios

Cada creacion, actualizacion o eliminacion exitosa de un movimiento o movimiento
programado genera un evento de negocio. Los movimientos generados desde una
programacion tambien generan `transaction.created`. Los eventos llevan:

- `event.name`: `transaction.created`, `transaction.updated`,
  `transaction.deleted`, `scheduled_movement.created`,
  `scheduled_movement.updated` o `scheduled_movement.deleted`.
- `user.id`: UUID del usuario autenticado; no se registra su nombre ni correo.
- `movement.id`: identificador del movimiento o de la programacion.
- `movement.type`: `income` (ingreso), `expense` (gasto), `transfer`
  (transferencia), `informational` (informativo), o `unknown`.
- `movement.source`: `manual` para movimientos solicitados por el usuario o
  `scheduled` para programaciones y movimientos generados por ellas.
- `event.outcome`: `success`. No se emiten eventos de exito si falla la escritura;
  las peticiones fallidas mantienen sus logs HTTP y trazas habituales.

No se incluyen importes, descripciones, notas, nombres de cuentas, correos ni
cuerpos. Se usa una lista explicita de campos, no el objeto completo. Los logs
son telemetria operativa, no una auditoria transaccional garantizada: pueden
perderse y no deben utilizarse como registro contable.

El worker de recordatorios no emite logs informativos cuando no hay trabajo;
con `LOG_LEVEL=debug` se ven sus ciclos. Como el valor predeterminado de la API
es `debug`, configurar `LOG_LEVEL=info` en produccion para evitar ese ruido y
conservar los eventos de negocio. Una notificacion completada produce un
solo evento `reminder_notification.sent` con `user.id` y `reminder_id`. Los
problemas siguen generando advertencias sin contenido del correo o del
recordatorio. Los mensajes HTTP siguen siendo independientes de los eventos de
negocio para diagnosticar las peticiones.

En OpenObserve, buscar `event_name` y agregar columnas como `user_id`,
`movement_type`, `movement_source` y `movement_id` si el colector normaliza los
puntos a guiones bajos; los nombres exactos dependen de su configuracion. Los
registros historicos no cambian: los nuevos eventos aparecen despues del
despliegue y de que se realicen las operaciones.

## Metricas

- `http.server.requests`, `http.server.errors`,
  `http.server.request.duration` y `http.server.active_requests`.
- `db.client.operations`, `db.client.errors` y
  `db.client.operation.duration`, con operacion y resultado limitados.
- Metricas de runtime `go.*` proporcionadas por la instrumentacion oficial.
- Metricas HTTP de cliente si se conecta el transporte `otelhttp` a un cliente.

Las duraciones son histogramas en segundos. `http.response.status_code`
permite desglosar peticiones por codigo. No agregar IDs, rutas concretas,
correos ni otros valores unicos a las etiquetas.

## Agregar instrumentacion

Para una operacion relevante, propagar el contexto y registrar solo errores
inesperados con una categoria fija:

```go
ctx, span := observability.StartOperation(ctx, "transaction.create")
defer span.End()
if err := repository.Create(ctx, transaction); err != nil {
    observability.RecordFailure(span, "transaction_create_failed")
    return err
}
```

Para una metrica nueva, crear el instrumento una vez durante la inicializacion
y comprobar el error:

```go
counter, err := otel.Meter("finances/example").Int64Counter("example.operations")
if err != nil {
    return err
}
counter.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", "create")))
```

## Verificacion

```sh
go test ./...
go build -o /tmp/finances-api ./cmd/api
```

Con el Collector y un backend de observabilidad configurados, hacer una
peticion autenticada, buscar su `trace_id` en los logs y comprobar la traza y
las metricas correspondientes. Revisar tambien el comportamiento con el
Collector temporalmente desconectado antes de desplegar.

## Ciclo de vida y limites

Los exportadores son asincronos y usan limites de cola y timeout; si el Collector
no esta disponible, la API sigue atendiendo y se registran errores de exportacion.
La cola puede perder datos cuando se llena. `SIGTERM`, `SIGINT` y errores de
arranque despues de la inicializacion ejecutan `Shutdown` con timeout. Se espera
al worker de recordatorios con otro timeout antes de cerrar los proveedores.
Un `SIGKILL` o fallo abrupto puede perder datos.

Fiber v2/fasthttp no proporciona cancelacion fiable por desconexion individual
del cliente. El contexto se cancela al terminar la peticion y conserva la
senal de cierre del servidor, pero no promete cancelacion inmediata por
desconexion. `net/smtp` tampoco cancela una llamada ya iniciada. El Collector,
la recoleccion de stdout deben verificarse en el entorno de despliegue.
