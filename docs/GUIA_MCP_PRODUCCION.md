# Guía para conectar Finai MCP en producción

## 1. URL pública del MCP

En Coolify debes crear un dominio para el servicio `mcp`. Por ejemplo:

```text
https://mcp.tudominio.com
```

La URL que debes registrar en OpenCode, Claude Code u otro cliente MCP es:

```text
https://mcp.tudominio.com/mcp
```

El dominio debe apuntar al servicio `mcp` usando el puerto interno:

```text
8090
```

No publiques `8090` directamente en el host. El Compose de producción de este
repositorio solo incluye la API; si se necesita MCP remoto, configúralo como
servicio separado detrás de un proxy.

## 2. Variables necesarias en Coolify

Configura estas variables en el recurso de producción:

```env
APP_ENV=production
DATABASE_HOST=host
DATABASE_PORT=5432
DATABASE_USER=usuario
DATABASE_PASSWORD=tu-password
DATABASE_NAME=base
DATABASE_SSLMODE=verify-full
JWT_SECRET=tu-clave-aleatoria-segura
ENCRYPTION_KEY=tu-clave-base64-de-32-bytes
CORS_ALLOWED_ORIGINS=https://tu-frontend.com
FINAI_API_URL=https://api.tudominio.com/api/v1
FINAI_PUBLIC_URL=https://mcp.tudominio.com
FINAI_MCP_TRANSPORT=http
FINAI_MCP_HTTP_ADDR=:8090
```

`FINAI_API_URL` y `FINAI_PUBLIC_URL` deben usar HTTPS en producción.

## 3. Verificar el descubrimiento OAuth

Desde tu computadora ejecuta:

```bash
curl https://mcp.tudominio.com/.well-known/oauth-authorization-server
```

Debe responder JSON con endpoints similares a:

```json
{
  "authorization_endpoint": "https://mcp.tudominio.com/oauth/authorize",
  "token_endpoint": "https://mcp.tudominio.com/oauth/token",
  "registration_endpoint": "https://mcp.tudominio.com/oauth/register"
}
```

## 4. Verificar que el MCP esté protegido

Ejecuta:

```bash
curl -i https://mcp.tudominio.com/mcp
```

La respuesta esperada es:

```text
HTTP/1.1 401 Unauthorized
```

Eso confirma que el servidor no permite consultar datos sin autenticación.

## 5. Conectar OpenCode

Agrega el servidor:

```bash
opencode mcp add finai --url https://mcp.tudominio.com/mcp
```

Inicia la autorización:

```bash
opencode mcp auth finai
```

El navegador se abrirá automáticamente:

1. Inicia sesión en Finai.
2. Revisa los permisos solicitados.
3. Presiona **Autorizar conexión**.
4. Regresa a OpenCode.

Comprueba el estado:

```bash
opencode mcp list
```

El servidor `finai` debe aparecer autenticado.

## 6. Probar herramientas del MCP

Después de autenticar, prueba desde OpenCode:

```text
Lista mis cuentas de Finai.
```

```text
Lista mis categorías disponibles.
```

```text
Registra un gasto de 250 pesos en mi cuenta Efectivo con la categoría Comida.
```

```text
Genera un reporte financiero del mes actual.
```

El MCP solo debe devolver o modificar datos del usuario que autorizó la conexión.

## 7. Conectar Claude Code

Usa la misma URL remota:

```text
https://mcp.tudominio.com/mcp
```

Si Claude Code muestra una opción de autenticación OAuth, continúa con el navegador, inicia sesión y autoriza la conexión. No copies tokens manualmente.

Si la versión instalada solo acepta servidores locales STDIO, usa el binario local de Finai en lugar de la URL remota.

## 8. Meta Muse y ChatGPT

La conexión depende de que la versión del cliente admita MCP remoto mediante Streamable HTTP y OAuth dinámico.

Cuando el cliente permita agregar un servidor MCP remoto, usa:

```text
https://mcp.tudominio.com/mcp
```

El cliente debe abrir el navegador y enviar al usuario a:

```text
https://mcp.tudominio.com/oauth/authorize
```

Si el cliente no ofrece MCP remoto u OAuth, no funcionará con esta URL; en ese caso no se debe pegar un JWT manualmente ni crear una integración propietaria.

## 9. Errores comunes

### `404 Not Found`

Revisa que la URL termine en `/mcp` y que el dominio de Coolify apunte al servicio `mcp`, puerto `8090`.

### `401 Unauthorized`

Es normal cuando se ejecuta `curl` sin token. Usa `opencode mcp auth finai` para iniciar OAuth.

### `invalid_request`

Vuelve a agregar el servidor usando exactamente:

```bash
opencode mcp add finai --url https://mcp.tudominio.com/mcp
```

### `invalid_grant`

El código OAuth expiró o ya fue usado. Ejecuta nuevamente:

```bash
opencode mcp auth finai
```

### `502` o `503`

Revisa los logs del servicio `mcp` y confirma que `FINAI_API_URL` apunte a la API correcta.

### Error de puerto `8090 already allocated`

El Compose ya fue corregido para no publicar el puerto en el host. Debe usar:

```yaml
expose:
  - "8090"
```

Después vuelve a desplegar la rama `master`.

## 10. Checklist final

- [ ] El dominio del MCP usa HTTPS.
- [ ] `FINAI_PUBLIC_URL` coincide exactamente con el dominio público.
- [ ] `FINAI_API_URL` apunta a la API HTTPS.
- [ ] El servicio `mcp` usa el puerto interno `8090`.
- [ ] `curl /.well-known/oauth-authorization-server` devuelve JSON.
- [ ] `curl /mcp` sin token responde `401`.
- [ ] OpenCode completa `opencode mcp auth finai`.
- [ ] OpenCode puede listar cuentas.
- [ ] OpenCode puede crear un movimiento de prueba.
- [ ] El movimiento aparece únicamente en la cuenta del usuario autenticado.
