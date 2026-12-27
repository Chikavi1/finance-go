# finances-go

Comandos utiles para levantar base, correr migraciones y seeders sin instalar dependencias locales.

## Requisitos

- Docker
- Docker Compose
- Make

## Servicios

Levantar todo:

```bash
docker compose up -d --build
```

## Produccion

`docker-compose.prod.yml` levanta solo la API. Configura un archivo privado
`.env.prod` en el servidor, fuera del control de versiones, con permisos
restringidos. Debe incluir `APP_ENV=production`, `DATABASE_HOST`, `DATABASE_PORT`,
`DATABASE_USER`, `DATABASE_PASSWORD`, `DATABASE_NAME`, `DATABASE_SSLMODE` para
la base de datos externa, `ENCRYPTION_KEY`, `CORS_ALLOWED_ORIGINS` y un
`JWT_SECRET` seguro. La API construye su conexion
con esos campos; ya no usa `DATABASE_URL`. Usa `DATABASE_SSLMODE=verify-full`
cuando el servidor y sus certificados lo permitan. Configura tambien SMTP y
las demas variables que utilice tu instalacion;
revisa `.env.example` como referencia, sin usar sus credenciales de ejemplo.
Las variables del archivo quedan disponibles en el entorno del contenedor y
pueden ser leidas por quien tenga acceso administrativo a Docker.
Para conectar con `DATABASE_HOST=postgres18`, la API se une a la red Docker
externa existente `postgres18_default`. La red debe existir antes del despliegue;
Compose no crea ni modifica el contenedor PostgreSQL.
La API escucha en `127.0.0.1:8081` del VPS; un proxy instalado en el host puede
dirigirle las solicitudes HTTPS. Un proxy en otro contenedor necesita una red
Docker compartida para alcanzar la API; su `127.0.0.1` no es el del host.

```bash
docker compose -f docker-compose.prod.yml up -d --build
```

Cambiar el Compose no detiene los contenedores de servicios anteriores. Antes
de retirarlos, identifica los contenedores y volumenes en uso y verifica los
respaldos; no elimines volumenes que puedan contener datos necesarios.

La configuracion de trazas, metricas y logs esta documentada en
[Observabilidad](docs/observability.md).

### Despliegue automatico

El workflow [Deploy Finance Go](.github/workflows/deploy.yml) analiza los
cambios con Gitleaks y Trivy. En pushes a `main` o `master`, o ejecuciones
manuales desde esas ramas, construye la imagen, la analiza y solo publica en GHCR
y despliega si todos los controles pasan. Ambas ramas despliegan a la misma
produccion; coordina su uso para evitar desplegar una version anterior. Trivy
bloquea vulnerabilidades `HIGH` o `CRITICAL`, incluso si no tienen correccion
disponible. Los PR hacia `main`, `master` o `development` ejecutan los controles de secretos y dependencias sin
desplegar. Gitleaks revisa el historial completo en cada ejecucion, incluidos
los cambios incorporados por commits de merge. Los hallazgos historicos tambien
bloquean el despliegue.

Configura estos secretos en el environment `production` de GitHub:

- `VPS_HOST`, `VPS_USER` y `VPS_SSH_KEY`: conexion SSH con una clave dedicada.
- `VPS_SSH_FINGERPRINT`: huella SHA256 de la clave publica del servidor SSH,
  obtenida y verificada por un canal de confianza.
- `VPS_PORT`: puerto SSH; si se omite se usa 22.

Instala en el VPS Docker y Docker Compose compatible con `up --wait`. El usuario
SSH debe poder usar Docker y escribir en `/opt/finance-go`, donde debe existir
el archivo privado `.env.prod` con permisos restrictivos. Configura la
`ENCRYPTION_KEY` original antes de desplegar una base con datos cifrados: no
la sustituyas por una nueva. Revisa tambien las migraciones indicadas abajo;
el workflow no las ejecuta de forma independiente.

El workflow copia solo `docker-compose.prod.yml` al VPS, sustituyendo ese
archivo; no copia ni modifica `.env.prod`. Publica las etiquetas `latest` y
el SHA del commit, y despliega esta ultima. Si el paquete GHCR es privado, el
usuario que ejecuta Docker en el VPS debe autenticarse previamente con acceso
de solo lectura al paquete. El workflow no elimina contenedores huerfanos ni
realiza rollback automatico si falla el arranque.

## Migraciones

Migrar con una sola orden (usa Docker, no requiere `migrate` local):

```bash
make migrate
```

Migrar con el target anterior (solo migraciones en `root`):

```bash
make migrate-up-docker
```

Los targets `make migrate-up` y `make migrate-down` usan la herramienta externa
`migrate`, que requiere `DATABASE_URL` como variable del comando; la API no la usa.

## Seeder

Seeder con una sola orden (usa Docker, no requiere `go` local):

```bash
make seed-docker
```

Migracion + seeder:

```bash
make migrate-seed
```

## Flujo completo

Bootstrap no destructivo (levanta DB + migra + seed):

```bash
make db-bootstrap
```

Reset total destructivo (borra volumenes y vuelve a crear todo):

```bash
make db-reset-seed
```

## Conexion en Adminer

- URL: `http://localhost:8081`
- Sistema: `PostgreSQL`
- Servidor: `db`
- Usuario: `root`
- Contrasena: `root`
- DB sugerida: `postgres` o `root` (segun donde ejecutes migraciones/seed)

## Comandos directos sin Make

Migrar `postgres`:

```bash
docker run --rm --network finances-go_default -v "$PWD/migrations:/migrations" migrate/migrate -path=/migrations -database "postgres://root:root@db:5432/postgres?sslmode=disable" up
```

Migrar `root`:

```bash
docker run --rm --network finances-go_default -v "$PWD/migrations:/migrations" migrate/migrate -path=/migrations -database "postgres://root:root@db:5432/root?sslmode=disable" up
```

Seeder en `postgres`:

```bash
docker run --rm --network finances-go_default -v "$PWD:/app" -w /app -e DATABASE_HOST=db -e DATABASE_PORT=5432 -e DATABASE_USER=root -e DATABASE_PASSWORD=root -e DATABASE_NAME=postgres -e DATABASE_SSLMODE=disable golang:1.26-alpine go run ./cmd/seed
```

Seeder en `root`:

```bash
docker run --rm --network finances-go_default -v "$PWD:/app" -w /app -e DATABASE_HOST=db -e DATABASE_PORT=5432 -e DATABASE_USER=root -e DATABASE_PASSWORD=root -e DATABASE_NAME=root -e DATABASE_SSLMODE=disable golang:1.26-alpine go run ./cmd/seed
```

Las migraciones automáticas están desactivadas por defecto en producción;
el esquema se administra por separado. Existen dos migraciones `000013`, por
lo que deben revisarse y resolverse antes de ejecutarlas. Una elimina datos
de adjuntos y otra columnas de saldo: verifica respaldos y el estado real de
la base antes de proceder. La funcionalidad de adjuntos fue retirada.

## Servidor MCP de Finai

El servidor se ejecuta localmente por `stdio` desde un cliente compatible con
MCP. Usa la API de Finai con la cuenta indicada en la configuración del
proceso. Arranca la API y compila el ejecutable desde este repositorio.

```bash
go build -o bin/finai-mcp ./cmd/finai-mcp
```

Ejemplo para un cliente que configura servidores mediante `mcpServers`.
Sustituye la ruta por la ruta absoluta al ejecutable y configura las
credenciales en el entorno privado del cliente.

```json
{
  "mcpServers": {
    "finai": {
      "command": "/ruta/absoluta/finance-go/bin/finai-mcp",
      "env": {
        "FINAI_API_URL": "http://localhost:8080/api/v1",
        "FINAI_EMAIL": "<correo de Finai>",
        "FINAI_PASSWORD": "<contraseña de Finai>"
      }
    }
  }
}
```

`FINAI_API_URL` puede omitirse para la API local. Usa HTTPS si la API se
ejecuta fuera de localhost. Si tu cliente permite inyectar secretos desde el
entorno o un gestor de credenciales, proporciona `FINAI_PASSWORD` por esa vía.

| Herramienta | Uso |
| --- | --- |
| `listar_cuentas` | Consulta las cuentas, su moneda y sus identificadores. |
| `listar_categorias` | Consulta las categorías disponibles. |
| `sugerir_categorias` | Busca coincidencias con nombres de categorías y descripciones previas del último año. Devuelve una lista vacía si no hay coincidencias. |
| `registrar_movimiento` | Crea ingresos, gastos, transferencias o movimientos informativos. La fecha se indica como `YYYY-MM-DD`. |
| `crear_categoria` | Crea una categoría de ingreso o gasto. |
| `listar_movimientos` | Consulta un rango de fechas, con filtros opcionales por cuenta y tipo. |
| `reporte_financiero` | Resume ingresos, gastos, flujo neto y totales por categoría y moneda. Excluye transferencias e informativos de los totales. |

Ejemplos para pedirle al asistente

- «Sugiere una categoría para un gasto con descripción “Supermercado”.»
- «Registra un gasto de 350 el 2026-11-27 en mi cuenta Efectivo. Usa “Comida” si existe.»
- «Resume mis ingresos y gastos de noviembre de 2026 por moneda y categoría.»

Cada llamada a `registrar_movimiento` crea un registro nuevo. Si una escritura
pierde la conexión antes de mostrar el resultado, consulta los movimientos
antes de volver a enviarla.
### Seguridad de datos y MCP remoto

La API cifra campos financieros de transacciones con AES-256-GCM. Configure `ENCRYPTION_KEY` con 32 bytes codificados en base64 (o 64 caracteres hexadecimales) y conserve una copia fuera del repositorio. Perder esta clave hace imposible recuperar los datos; para restaurar un respaldo, configure la misma clave antes de iniciar la API. La migración `000012` agrega columnas de ciphertext y, cuando se habilitan las migraciones automáticas, el arranque cifra los registros existentes dentro de una transacción y neutraliza los valores heredados.

```bash
# Solo para una instalación nueva, nunca para sustituir una clave existente:
export ENCRYPTION_KEY="$(openssl rand -base64 32)"
go test ./...
go run ./cmd/api
```

No se escriben montos ni descripciones descifrados en logs. Las respuestas se descifran únicamente a través de repositorios que ya reciben el `user_id` validado por JWT.

El binario MCP mantiene el transporte local STDIO (`go run ./cmd/finai-mcp`). También ofrece Streamable HTTP autenticado:

```bash
FINAI_MCP_TRANSPORT=http FINAI_API_URL=http://localhost:8080/api/v1 \
  go run ./cmd/finai-mcp
```

Conecte `http://localhost:8090/mcp` en clientes que permitan MCP remoto y envíe un access token JWT de la sesión de Finai. Las solicitudes sin bearer token, con token expirado o perteneciente a otro usuario son rechazadas. El endpoint publica metadata de recurso protegido en `/.well-known/oauth-protected-resource`.

El servidor incluye registro dinámico (`/oauth/register`), Authorization Code + PKCE S256 (`/oauth/authorize`), intercambio (`/oauth/token`) y renovación mediante el refresh token de Finai. La pantalla de autorización solicita las credenciales de Finai y ofrece Autorizar/Cancelar. OpenCode y Claude Code pueden usar STDIO o el endpoint remoto; Meta Muse y ChatGPT dependen del soporte MCP/OAuth de su versión.
