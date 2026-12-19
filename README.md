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
la base de datos externa y un `JWT_SECRET` seguro. La API construye su conexion
con esos campos; ya no usa `DATABASE_URL`. Usa `DATABASE_SSLMODE=verify-full`
cuando el servidor y sus certificados lo permitan. Configura tambien el almacenamiento
externo (`MINIO_*`), SMTP y las demas variables que utilice tu instalacion;
revisa `.env.example` como referencia, sin usar sus credenciales de ejemplo.
Las variables del archivo quedan disponibles en el entorno del contenedor y
pueden ser leidas por quien tenga acceso administrativo a Docker.

```bash
docker compose -f docker-compose.prod.yml up -d --build
```

Cambiar el Compose no detiene los contenedores de servicios anteriores. Antes
de retirarlos, identifica los contenedores y volumenes en uso y verifica los
respaldos; no elimines volumenes que puedan contener datos necesarios.

La configuracion de trazas, metricas y logs esta documentada en
[Observabilidad](docs/observability.md).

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
