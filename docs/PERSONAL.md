# Versión personal de Nimbus

Fork de uso personal de [Turbootzz/Nimbus](https://github.com/Turbootzz/Nimbus). Parte de la rama `docs/roadmap-distribution` del autor (todo lo previsto para la versión posterior a la 2.0.0) y añade funciones propias para el homelab.

No es una versión oficial. No se abren solicitudes de cambio contra el repositorio original desde aquí.

## Ramas

| Rama | Para qué |
|---|---|
| `personal` | La versión que se despliega. Cada cambio que llega aquí compila la imagen. |
| `tanda-<n>` y otras de trabajo | Trabajo en curso. Se fusionan en `personal` con una solicitud de cambio dentro del fork, que pasa las comprobaciones sin publicar nada. Git no admite una rama `personal/algo` mientras exista `personal`. |
| El resto | Copia de las ramas del autor. No se tocan. |

## Compilación

El flujo `.github/workflows/personal.yml` pasa las mismas comprobaciones que el CI del autor (formato, `go vet`, pruebas del backend con PostgreSQL, lint, tipos y pruebas del frontend) y, en la rama `personal`, publica:

- `ghcr.io/ismatron/nimbus:personal`
- `ghcr.io/ismatron/nimbus:personal-<commit>`, para volver a una compilación anterior.

## Reglas para no chocar con el autor

1. **Migraciones con prefijo 9** (`900001_nombre.up.sql`). El migrador apunta cada migración por su nombre de fichero, así que las del autor se siguen aplicando aunque las propias tengan un número mayor.
2. **Ficheros nuevos antes que modificados.** Cada integración es un fichero que se registra solo.
3. **Textos**: cada texto nuevo de la interfaz va al menos en `frontend/messages/en.json` y `es.json`.

## Funciones propias

| N.º | Función | Estado |
|---|---|---|
| 1 | Sesión de «Recordarme» configurable (`REMEMBER_ME_DAYS`) | Tanda 1 |
| 10 | Integración Technitium DNS | Tanda 1 |
| 12 | Integración What's Up Docker | Tanda 1 |
| 13 | Integración Plex | Tanda 1 |
| 15 | Integración n8n | Tanda 1 |
| 6, 7, 8, 9 | Intervalo y códigos por tarjeta, comprobaciones TCP y DNS, caducidad de certificados, modo mantenimiento | Tanda 2, pendiente |
| 11, 14, 16, 20 | NetAlertX, Railway, widget de FRED, MCP con escritura | Tanda 3, pendiente |
| 2, 3, 4, 5, 17, 18, 19 | Solo lectura desde casa, subgrupos, etiquetas, Raindrop, versión nueva por tarjeta, botón de la 3060, widget de acción | Tanda 4, pendiente |

### Sesión de «Recordarme»

`REMEMBER_ME_DAYS` fija cuántos días dura una sesión iniciada con «Recordarme» marcado. Por defecto 30, como en el original; admite de 1 a 365. Un valor no válido deja los 30 días.

### Integraciones nuevas

| Aplicación | Cifras | Credenciales | Notas |
|---|---|---|---|
| Technitium DNS | consultas, % bloqueadas, % desde caché, clientes (última hora) | token de API | Token de un usuario que solo pueda ver el panel (Administration → Sessions → Create Token). Se envía en el cuerpo de la petición, nunca en la URL. |
| What's Up Docker | contenedores vigilados, con actualización | token, usuario y contraseña, o ninguna | Lee `/api/containers`. Token personal como `Bearer`; usuario y contraseña para instancias con autenticación básica. |
| Plex | reproducciones, transcodificando vídeo, bibliotecas | token | El `X-Plex-Token` de la cuenta. Lee `/status/sessions` y `/library/sections`. |
| n8n | flujos activos, ejecuciones con error en 24 h | clave de API | Settings → n8n API. Cuenta como mucho 250 errores («250+»). |

## Desplegar como beta, junto al Nimbus de siempre

`docker-compose.personal.yml` levanta un segundo Nimbus (proyecto `nimbus-beta`, puerto 3002) con su propia base de datos. **Nunca debe apuntar a `nimbus-db`**: las migraciones de esta versión solo van hacia delante.

En el host de Proxmox:

```bash
# 1. Copiar el compose al LXC 113
curl -fsSL https://raw.githubusercontent.com/IsmaTron/Nimbus/personal/docker-compose.personal.yml -o /root/nimbus-beta-compose.yaml
pct exec 113 -- mkdir -p /opt/stacks/nimbus-beta
pct push 113 /root/nimbus-beta-compose.yaml /opt/stacks/nimbus-beta/compose.yaml

# 2. Crear contenedores y volúmenes, y arrancar solo la base de datos
pct exec 113 -- docker compose -f /opt/stacks/nimbus-beta/compose.yaml create
pct exec 113 -- docker compose -f /opt/stacks/nimbus-beta/compose.yaml start db

# 3. Copiar la base de datos y el volumen uploads (iconos y claves) del Nimbus actual
pct exec 113 -- sh -c 'docker exec nimbus-db pg_dump -U nimbus -d nimbus -Fc | docker exec -i nimbus-beta-db pg_restore -U nimbus -d nimbus --clean --if-exists --no-owner'
pct exec 113 -- docker run --rm -v nimbus_uploads_data:/from:ro -v nimbus-beta_uploads_data:/to alpine sh -c 'cp -a /from/. /to/'

# 4. Apagar los avisos en el beta, para no recibir cada caída dos veces
pct exec 113 -- docker exec nimbus-beta-db psql -U nimbus -d nimbus -c "UPDATE webhooks SET enabled = false"

# 5. Arrancar
pct exec 113 -- docker compose -f /opt/stacks/nimbus-beta/compose.yaml up -d
```

Antes del paso 3, comprueba el nombre del volumen del Nimbus actual con `pct exec 113 -- docker volume ls | grep uploads`.

Después: registro A `nimbus-beta` hacia `192.168.1.22` en Technitium y este bloque en `/root/Caddyfile`:

```
nimbus-beta.home.arpa {
	import solo_local
	import sin_tailscale
	reverse_proxy 192.168.1.23:3002
}
```

Actualizar el beta tras una compilación nueva:

```bash
pct exec 113 -- docker compose -f /opt/stacks/nimbus-beta/compose.yaml pull
pct exec 113 -- docker compose -f /opt/stacks/nimbus-beta/compose.yaml up -d
```

## Traer los cambios del autor

```bash
git remote add upstream https://github.com/Turbootzz/Nimbus.git   # solo la primera vez
git fetch upstream
git checkout personal
git merge upstream/develop      # o upstream/main cuando publique la versión
git push
```
