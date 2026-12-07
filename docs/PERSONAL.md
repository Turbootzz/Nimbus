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

El flujo `.github/workflows/personal.yml` pasa las mismas comprobaciones que el CI del autor (formato, `go vet`, pruebas del backend con PostgreSQL, lint, tipos y pruebas del frontend). En una solicitud de cambio compila además la imagen sin publicarla, que es donde se ejecuta la compilación de producción del frontend. En la rama `personal` publica:

- `ghcr.io/ismatron/nimbus:personal`
- `ghcr.io/ismatron/nimbus:personal-<commit>`, para volver a una compilación anterior.

## Reglas para no chocar con el autor

1. **Migraciones con prefijo 9** (`900001_nombre.up.sql`). El migrador apunta cada migración por su nombre de fichero, así que las del autor se siguen aplicando aunque las propias tengan un número mayor.
2. **Ficheros nuevos antes que modificados.** Cada integración es un fichero que se registra solo; los datos propios van en tablas aparte.
3. **Textos**: cada texto nuevo de la interfaz va en los cinco ficheros de `frontend/messages/`. Las pruebas exigen que todos tengan las mismas claves que `en.json`.
4. **Nada nuevo en `backend/cmd/server/`**: el `.gitignore` del autor ignora `server`, y un fichero nuevo ahí no llega al repositorio.

Ficheros del autor que esta versión modifica (donde puede haber conflictos al traer sus cambios): `backend/cmd/server/main.go`, `internal/services/health_check.go`, `internal/workers/health_monitor.go`, `internal/middleware/auth_middleware.go`, `internal/integrations/integration.go` y `registry.go`, `internal/mcpserver/server.go` y `tools.go`, `internal/models/group.go`, los manejadores de sesión (`auth_handler.go`, `oauth_handler.go`) y, en el frontend, `ServiceCard`, `ServicesGrid`, `ServiceIcon`, `DashboardView`, `GroupSections`, `GroupForm`, `CommandPalette`, `UserMenu`, `widgets/registry.ts`, `lib/api.ts`, `lib/tiles.ts`, `lib/dashboard-store.ts`, `types/index.ts`, `styles/globals.css` y las páginas de inicio de sesión, detalle de servicio e integraciones.

## Funciones propias

Todo el cableado está en `backend/internal/personal/personal.go`; `main.go` solo lo llama. Los datos propios van en tablas aparte (`service_checks`, `service_tags`, `group_parents`, `service_releases`, `raindrop_links`, `group_layouts`, `login_accounts`), sin tocar las del autor.

| N.º | Función | Dónde se usa |
|---|---|---|
| 1 | Sesión de «Recordarme» configurable | Variable `REMEMBER_ME_DAYS` |
| 2 | Solo lectura sin contraseña desde la red de casa | Variables `LAN_GUEST_*`; botón en la página de inicio de sesión |
| 3 | Subgrupos (un nivel), como bloques rotulados dentro de la pestaña o sección del padre | Editar un grupo → «Dentro del grupo» |
| 4 | Etiquetas y filtro `#etiqueta` | Detalle del servicio → «Comprobaciones y extras»; buscador (`Ctrl+K`) |
| 5 | Sincronización con Raindrop que no resucita lo borrado | Integración Raindrop.io → botones «Adopt» y «Sync» |
| 6 | Intervalo y códigos HTTP aceptados por tarjeta | Detalle del servicio |
| 7 | Comprobaciones TCP y DNS | Detalle del servicio |
| 8 | Caducidad del certificado | Marca en la tarjeta a 15 días o menos; detalle del servicio |
| 9 | Modo mantenimiento | Detalle del servicio (30 min, 2 h u 8 h) |
| 10–15 | Integraciones Technitium, NetAlertX, What's Up Docker, Plex, Railway y n8n | Ajustes → Integraciones |
| 16 | Widget de FRED con minigráfica | Añadir widget → «Series de FRED» (necesita la integración FRED) |
| 17 | Versión nueva por tarjeta | Detalle del servicio → repositorio de GitHub |
| 18 | Cambiar la RTX 3060 de VM | Integración «Proxmox VM switch» + widget «Botón de acción» |
| 19 | Widget de acción (webhook, flujo de n8n) | Integración «Webhook action» + widget «Botón de acción» |
| 20 | MCP para ver y organizar el panel: pestañas, secciones, tarjetas, diseño libre, etiquetas | Token con permisos `mcp` y `write:services`; cliente MCP apuntando a `/mcp` |
| 21 | Doce estilos de mosaico más | Editar un grupo → «Estilo de mosaico» |
| 22 | Diseño libre por pestaña: secciones con ancho, tarjetas de cualquier tamaño y en cualquier celda | Modo edición → «Esta pestaña» → «Diseño libre» |
| 23 | Organizador: todas las pestañas y secciones en una pantalla, como lista o como tablero | Modo edición → «Panel» → «Organizar pestañas y secciones…» |
| 24 | Barra de pestañas en varias filas o como barra lateral | Modo edición → «Panel» → «Pestañas» |
| 25 | Barra de edición: todo lo del modo edición en una barra con tres menús | Modo edición, en la vista de pestañas |
| 26 | Fondo con un degradado hecho del color del grupo de la pestaña abierta | Modo edición → «Panel» → «Fondo» |
| 27 | Cuentas de acceso: el correo con el que se entra en cada servicio, en su tarjeta y con botón de copiar | Modo edición → «Panel» → «Cuentas de acceso…» |

### 1. Sesión de «Recordarme»

`REMEMBER_ME_DAYS` fija cuántos días dura una sesión iniciada con «Recordarme» marcado. Por defecto 30, como en el original; admite de 1 a 365. Un valor no válido deja los 30 días.

### 2. Solo lectura desde casa

Un navegador de la red de casa entra sin contraseña con una sesión que solo puede leer: cualquier petición que no sea `GET` responde 403. Apagado mientras no se definan las variables.

| Variable | Para qué | Valor para este homelab |
|---|---|---|
| `LAN_GUEST_EMAIL` | La cuenta con la que entran los invitados. Nunca un administrador: si lo es, no entra nadie. | Una cuenta nueva solo para esto |
| `LAN_GUEST_NETWORKS` | Redes que cuentan como «casa» | `192.168.1.0/24,192.168.50.0/24` |
| `LAN_GUEST_EXCLUDE` | Direcciones de esas redes que no cuentan | `192.168.1.25` (el router de subred de Tailscale: todo lo que llega por Tailscale viene de ahí) |
| `LAN_GUEST_PROXIES` | Proxies inversos a los que se les cree la cabecera `X-Forwarded-For` | `192.168.1.22` (Caddy) |

Cómo funciona y qué hay que saber:

- El invitado aterriza en el primer tablero que un administrador comparte con todos. Sin tablero compartido ve el panel (vacío) de la cuenta de invitado. Crea la cuenta desde Administración y **no guardes nada en ella**: quien entra como invitado puede leer todo lo que tenga.
- En un tablero compartido el invitado ve las marcas (mantenimiento, certificado, versión nueva), las etiquetas y los subgrupos, pero no cómo se comprueba cada servicio.
- La página de inicio de sesión entra sola como invitado. Para iniciar sesión con tu cuenta desde casa: menú de usuario → «Cerrar sesión»; aparece el formulario y el acceso de invitado pasa a ser un botón (en esa pestaña).
- La dirección del cliente sale de `X-Forwarded-For` **solo** cuando la conexión viene de un proxy de `LAN_GUEST_PROXIES`, y se toma la última dirección de la cadena que no sea un proxy de confianza. Caddy sustituye esa cabecera por la dirección real del cliente salvo que se le configure `trusted_proxies`; no lo configures para este sitio.
- Si Docker no conserva la dirección de origen (modo *rootless*, `userland-proxy` forzado), Nimbus ve la puerta de enlace del puente en vez de Caddy y nadie entra como invitado. No añadas esa puerta de enlace a `LAN_GUEST_PROXIES`: cualquiera que llegue al puerto 3002 podría entonces fingir su dirección.
- La interfaz no sabe que la sesión es de invitado: en el panel propio de la cuenta de invitado se ven los botones de un usuario normal y fallan con 403.

### 3. Subgrupos

Un grupo puede ir dentro de otro del mismo tablero, a un nivel. Al borrar el padre, el hijo vuelve al nivel superior.

- **Vista por secciones:** el subgrupo se ve sangrado bajo su padre.
- **Vista por pestañas:** el subgrupo no tiene pestaña propia. La pestaña del padre muestra primero sus tarjetas y después cada subgrupo bajo un rótulo con su nombre y el número de tarjetas; un subgrupo vacío no se rotula. En modo edición vuelve a haber una pestaña por grupo, para poder editar, borrar y arrastrar como siempre.

Para rotular un bloque de tarjetas dentro de una pestaña (por ejemplo «OSINT» dentro de Seguridad): crea un grupo con ese nombre, edítalo y elige el padre en «Dentro del grupo», y mueve a él las tarjetas.

### 4. Etiquetas

Hasta 10 por servicio, de 30 caracteres, en minúsculas. En el buscador, `#ia` lista los servicios con esa etiqueta y `#ia #seg` los que tienen las dos (la última vale como prefijo mientras se escribe).

### 5. Raindrop

Integración «Raindrop.io» (URL `https://api.raindrop.io`, token de prueba de una aplicación creada en *Settings → Integrations → For Developers*). Dos acciones en Ajustes → Integraciones:

1. **Adopt**, una vez: enlaza los marcadores que ya tienen tarjeta (misma dirección) y marca el resto como vistos sin crear nada.
2. **Sync**: crea una tarjeta sin monitorización por cada marcador que no se haya visto antes, en un grupo con el nombre de su colección (estilo *chips*). Como mucho 500 por ejecución.

Un marcador se trata una sola vez. Borrar su tarjeta no hace que vuelva en la siguiente sincronización. La opción `auto: yes` de la integración repite «Sync» cada 6 horas. Las tarjetas se crean sin icono.

### 6–9. Comprobaciones por servicio

En el detalle de cada servicio, bloque «Comprobaciones y extras»:

- **Tipo**: HTTP (el de siempre), puerto TCP (`equipo:puerto`) o consulta DNS (`nombre@servidor[:puerto]`, por ejemplo `nimbus.home.arpa@192.168.1.20`).
- **Códigos aceptados**: lista como `200-399,401`. Vacío equivale a 200–399.
- **Intervalo**: segundos entre comprobaciones, de 30 a 86400; 0 sigue a `HEALTH_CHECK_INTERVAL`. Solo sirve para comprobar **menos** a menudo que ese valor (60 s por defecto), nunca más.
- **Mantenimiento**: pausa las comprobaciones periódicas, y con ellas los avisos, durante el tiempo elegido. El estado se queda como estaba. «Comprobar ahora» sigue funcionando.
- **Certificado**: cada comprobación HTTPS apunta cuándo caduca el certificado. La tarjeta lleva una marca cuando faltan 15 días o menos, o ya ha caducado. **No envía avisos** por webhook: los avisos del autor solo saltan con cambios de estado.

### 10–15. Integraciones nuevas

| Aplicación | Cifras | Credenciales | Notas |
|---|---|---|---|
| Technitium DNS | consultas, % bloqueadas, % desde caché, clientes (última hora) | token de API | Token de un usuario que solo pueda ver el panel (Administration → Sessions → Create Token). Se envía en el cuerpo de la petición, nunca en la URL. |
| NetAlertX | conectados, nuevos, caídos, dispositivos | token | La dirección del servidor de API (puerto 20212) y el `API_TOKEN` de los ajustes. |
| What's Up Docker | contenedores vigilados, con actualización | token, usuario y contraseña, o ninguna | Lee `/api/containers`. Token personal como `Bearer`; usuario y contraseña para instancias con autenticación básica. |
| Plex | reproducciones, transcodificando vídeo, bibliotecas | token | El `X-Plex-Token` de la cuenta. Lee `/status/sessions` y `/library/sections`. |
| Railway | servicios, despliegues fallidos, último despliegue | token de cuenta | URL `https://backboard.railway.com`. Opción **Project** con el ID del proyecto. Un token de proyecto no vale. |
| n8n | flujos activos, ejecuciones con error en 24 h | clave de API | Settings → n8n API. Cuenta como mucho 250 errores («250+»). |
| FRED | último valor, anterior, fecha de una serie | clave de API | URL `https://api.stlouisfed.org`. Alimenta también el widget de FRED. |

### 16. Widget de FRED

Hasta cuatro series (ID tal como aparece en fred.stlouisfed.org, como `DGS10` o `VIXCLS`), cada una con su último valor y una minigráfica de los últimos 30, 90 o 250 valores.

### 17. Versión nueva por tarjeta

En el detalle del servicio se indica el repositorio de GitHub de la aplicación (`propietario/nombre`). Nimbus consulta la última versión publicada cada 6 horas (sin token: 60 consultas por hora como máximo, 20 repositorios por pasada). La primera versión que ve se da por instalada; cuando aparece otra, la tarjeta lleva una marca hasta pulsar «Marcar como vista». No sabe qué versión tienes instalada de verdad: compara con la última que diste por vista.

### 18. Cambiar la RTX 3060 de VM

Integración «Proxmox VM switch» (solo administradores): URL de Proxmox, token **propio** `usuario@pve!id=secreto` con solo `VM.Audit` y `VM.PowerMgmt` sobre las dos VM, y las opciones **Node**, **VM A** y **VM B** (100 y 101). Acciones «Switch to VM A» y «Switch to VM B»: apaga la otra VM con `shutdown` (espera hasta 150 s), y arranca la elegida; si la elegida ya estaba encendida sin la tarjeta, la reinicia. La petición vuelve al momento y el resultado queda en la cifra «Last switch» (hora del servidor). Si la otra VM no se apaga a tiempo, no arranca nada.

### 19. Botón de acción

Integración «Webhook action» (solo administradores): la URL completa del webhook, credenciales opcionales (token `Bearer` o usuario y contraseña) y un cuerpo JSON fijo. Su acción «Run» hace un `POST`. El widget «Botón de acción» pone en el tablero un botón para cualquier acción de una integración (webhook, cambio de VM, Raindrop); siempre pide confirmación, y en un tablero ajeno o en modo quiosco está desactivado.

### 20. MCP: ver y organizar el panel

El servidor MCP del autor (`/mcp`, ver [MCP.md](MCP.md)) deja a un asistente leer servicios, disponibilidad, widgets e integraciones. Aquí, además, puede ver cómo está organizado el panel y cambiarlo.

| Herramienta | Qué hace |
|---|---|
| `get_structure` | Un tablero como se ve: pestañas, secciones de cada pestaña y tarjetas (servicios y widgets) de cada una, en el orden de la página. Admite `tab` (solo una pestaña) y `no_tiles` (solo recuentos) |
| `get_layout` | El diseño libre de una pestaña (función 22), con la explicación de sus campos |
| `add_service`, `update_service` | Crear un servicio; cambiar nombre, dirección, descripción, icono, tamaño, comprobación o grupo de uno. Solo cambia lo que se indica |
| `move_service`, `move_services` | Llevar uno o varios servicios (hasta 100 por llamada) a una pestaña o sección |
| `set_service_tags` | Poner las etiquetas de un servicio (función 4) |
| `set_maintenance` | Mantenimiento de un servicio o de todos, en minutos; 0 lo termina (función 9) |
| `create_group`, `update_group` | Crear una pestaña o una sección dentro de una; cambiar nombre, color, estilo de mosaico o comprobación |
| `move_group` | Meter un grupo en una pestaña como sección, sacarlo como pestaña propia, o cambiar el orden |
| `set_layout`, `remove_layout` | Guardar el diseño libre de una pestaña (sustituye el documento entero) o quitarlo |
| `get_login_accounts` | Las cuentas de acceso (función 27): etiqueta, correo y los servicios que usan cada una |
| `set_login_accounts` | Sustituir la lista de cuentas. Las que conservan su `id` conservan sus servicios; las que faltan se quitan |
| `assign_login_account` | Decir con qué cuenta se entra en unos servicios (hasta 100 por llamada) o en todos los de una pestaña o sección; sin cuenta, se la quita |
| `delete_service`, `delete_group` | Borrar. **Apagadas** salvo que se pidan (abajo) |

Cómo está hecho y qué garantiza:

- **Mismas reglas que la web.** Las herramientas no tocan la base de datos: hacen las peticiones que haría la página contra la API REST del propio servidor (dentro del proceso, sin red) y con el token de quien llama. Los permisos, la propiedad de cada cosa, la validación y el bloqueo por fichero de configuración son los de la API, en un solo sitio. Un token no puede hacer por MCP nada que no pueda hacer con `curl`.
- **Permisos del token** (Ajustes → API Tokens): `mcp` para entrar; `read:services` para `get_structure` y `get_layout`; `write:services` para todo lo que cambia algo (incluye la lectura). Con solo `mcp` siguen funcionando las herramientas del autor.
- **Borrar es opcional.** `delete_service` y `delete_group` solo existen si el contenedor arranca con `MCP_ALLOW_DELETE=true`, y aun así piden repetir el nombre exacto en `confirm`. Sin esa variable, se borra desde la web.
- **Rastro.** Cada escritura deja una línea en el registro del contenedor: `MCP write: user=… PUT /services/… -> 200`. Se ve con `docker logs nimbus-beta 2>&1 | grep "MCP write"`.
- **Secretos.** Como en el resto del MCP, las direcciones se enseñan sin su parte de consulta ni credenciales (`?token=…`, `usuario:clave@`). Por eso `update_service` solo debe recibir `url` cuando la dirección cambia de verdad: lo dicen sus instrucciones.

Límites:

- Las herramientas que cambian algo trabajan sobre el tablero por defecto. `get_structure` lee cualquiera que el usuario pueda ver (`board`).
- Los widgets se leen, pero no se crean, editan ni mueven: la API del autor cierra los widgets a los tokens (pueden hacer que el servidor llame a otros sitios con credenciales guardadas) y aquí se respeta.
- No hay herramienta para el tipo de comprobación (HTTP, TCP, DNS), el repositorio de versiones ni el orden de las tarjetas dentro de un grupo.
- No hay deshacer. Un movimiento se deshace con otro; un borrado, no.
- `MCP_ALLOW_DELETE` vale para todos los tokens con `write:services` del servidor.

#### Conectar Claude a la beta

1. En `https://nimbus-beta.home.arpa`, **Ajustes → API Tokens**: crear un token con `mcp` y `write:services` (o `mcp` y `read:services` para uno que solo mire). Se enseña una vez.
2. El certificado es de la CA propia y Node no usa el almacén de Windows, así que el cliente necesita la raíz en un fichero PEM (por ejemplo `C:\certs\home-root.pem`).

**Claude Desktop** (Ajustes → Desarrollador → Editar configuración), con Node.js 18 o posterior instalado:

```json
{
  "mcpServers": {
    "nimbus": {
      "command": "npx",
      "args": [
        "-y",
        "mcp-remote",
        "https://nimbus-beta.home.arpa/mcp",
        "--transport",
        "http-only",
        "--header",
        "Authorization:${NIMBUS_AUTH}"
      ],
      "env": {
        "NIMBUS_AUTH": "Bearer nimbus_tu_token",
        "NODE_EXTRA_CA_CERTS": "C:\\certs\\home-root.pem"
      }
    }
  }
}
```

Si ya hay otros servidores en `mcpServers`, se añade `nimbus` junto a ellos. Después hay que cerrar Claude Desktop del todo y volver a abrirlo.

**Claude Code:**

```bash
claude mcp add --transport http nimbus https://nimbus-beta.home.arpa/mcp \
  --header "Authorization: Bearer nimbus_tu_token"
```

con `NODE_EXTRA_CA_CERTS` apuntando a la raíz en el entorno desde el que se lanza.

Comprobación sin Claude, desde un equipo que confíe en la CA:

```bash
curl -s https://nimbus-beta.home.arpa/mcp \
  -H "Authorization: Bearer nimbus_tu_token" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_structure","arguments":{"no_tiles":true}}}'
```

Los conectores que se añaden desde claude.ai (web y móvil) llaman desde los servidores de Anthropic, no desde el equipo: no llegan a un nombre `home.arpa`. Para eso haría falta publicar `/mcp` en internet, que no es el planteamiento de este panel.

Para borrar por MCP, en `docker-compose.yml` de la beta, bajo `environment:` del servicio, `MCP_ALLOW_DELETE: "true"`, y `docker compose up -d`.

### 21. Estilos de mosaico

Además de «Tarjetas» y «Chips», cada grupo (pestaña, sección o división) puede dibujar sus servicios de doce maneras más. Se elige al editar el grupo. Los widgets del grupo siguen siendo tarjetas, debajo de los servicios, igual que con los chips.

| Estilo | Qué muestra | Para qué |
|---|---|---|
| Compacta | Media altura: icono, nombre y una línea. Ancho de una o dos columnas | Marcadores |
| Lista | Una fila por servicio, con la descripción al lado | Divisiones largas |
| Ficha | La descripción entera, las etiquetas y el dominio | Herramientas que hay que recordar para qué sirven |
| Banner | Una fila a todo el ancho | Los pocos servicios que más importan |
| Destacado | El primero en grande y el resto pequeños a su lado | Un servicio principal y varios secundarios |
| Con acciones | Botones: abrir, copiar dirección, comprobar ahora y pausar 1 h | Servicios que se administran a diario |
| Iconos | El icono con el nombre debajo | Lanzador |
| Dock | Solo iconos en una barra; el nombre sale al pasar el ratón | Accesos rápidos |
| Píldoras | Solo el nombre, sobre el color del grupo | Muchos enlaces conocidos |
| Semáforo | Punto de estado y nombre, muy denso | Ver qué está caído |
| Monitor | Las últimas 24 horas de cada servicio (una barra por hora) y su latencia | Servicios con comprobación |
| Tabla | Nombre, dirección, etiquetas y estado, ordenable por columnas | Repasar listas largas |

Detalles:

- **Modo edición:** en todos los estilos cada servicio tiene su asa para arrastrar y su lápiz. El tamaño (1x1, 2x1, 2x2) solo existe en «Tarjetas»; «Compacta» conserva el ancho, con un botón 1x/2x.
- **Con acciones:** «Comprobar ahora» y «Pausar 1 h» solo salen en servicios con comprobación y nunca en un tablero ajeno ni en modo quiosco.
- **Monitor:** pide el historial de cada servicio al mostrarse (una petición por servicio, guardada un minuto). Pensado para grupos de servicios, no para cientos de marcadores.
- **Tabla:** el orden por columnas es solo de pantalla; no cambia el orden del panel. En modo edición no se ordena.
- **Vista de lista global:** el estilo del grupo manda sobre la vista «lista» de todo el panel, como ya hacían los chips.
- La migración `900006` amplía la restricción de `groups.tile_style`. Volver a la imagen del autor con grupos en un estilo nuevo exige pasarlos antes a «Tarjetas» (la migración inversa lo hace).

Las columnas de cada estilo siguen el ancho que tienen sus mosaicos, no el de la pantalla (consultas de contenedor de CSS sobre el envoltorio que dibuja `StyledTiles`). A página completa se ven como siempre; dentro de una sección estrecha de un diseño libre (función 22) pasan a menos columnas en vez de apretarse.

### 22. Diseño libre de una pestaña

En la vista de pestañas, cada pestaña puede tener un diseño propio. Se activa en modo edición desde el menú «Esta pestaña» de la barra de edición (función 25) con «Diseño libre», y se quita en el mismo menú con «Quitar diseño» (la pestaña vuelve a la rejilla de siempre; las tarjetas no cambian). Una pestaña sin diseño se ve y se edita exactamente como antes.

Con diseño, la página de la pestaña es una rejilla de 6, 8 o 12 columnas. Sus **secciones** son el grupo de la pestaña y los grupos que tiene dentro (función 3). Cada sección ocupa las columnas que se le den y se coloca al lado de las demás; dentro, cada tarjeta tiene su celda.

| Qué | Cómo |
|---|---|
| Ancho de una sección | Tirar de la barrita de su borde derecho (columna a columna), o el botón del rótulo, que salta entre ¼, ⅓, ½, ⅔, ¾ y todo |
| Orden de las secciones | Arrastrar el asa del rótulo sobre otra sección, o las flechas del teclado con el asa enfocada |
| Sección libre u ordenada | Botón «Libre»/«Ordenada». Ordenada: las tarjetas se recolocan solas, sin huecos. Libre: cada una se queda donde se suelta y empuja hacia abajo a las que pisa |
| Compactar | En una sección libre, sube las tarjetas hasta que chocan con otra |
| Mover una tarjeta | Arrastrar su asa a cualquier celda, de su sección o de otra. Soltarla en otra sección la cambia de grupo: vale cualquier punto de la sección (también su rótulo, una sección plegada o una con otro estilo de mosaico), su píldora en la barra de pestañas, u otra pestaña. Mientras se arrastra, una etiqueta junto al puntero dice a dónde va |
| Menú de la tarjeta | El botón ⋯, el botón derecho del ratón o `Intro` con la tarjeta enfocada: «Editar…», tamaños (pequeña, ancha, grande, toda la fila, u «Otro…» para la cuadrícula), «Mover a» (las secciones de la pestaña y, debajo, las demás pestañas con las suyas), «Fijar aquí» y «Eliminar». El doble clic sobre la tarjeta la edita |
| Tamaño de una tarjeta | Tirar de su esquina inferior derecha, o la etiqueta azul, que abre una cuadrícula para elegirlo. Cualquier ancho hasta el de su sección y hasta 12 filas |
| Fijar | «Fijar aquí» en el menú de la tarjeta, o `F` (secciones libres): las demás tarjetas la rodean en vez de empujarla. La fijada lleva un candado, que al pulsarlo la suelta |
| Plegar una sección | La flecha del rótulo, también fuera del modo edición. En un tablero propio se recuerda |
| Deshacer y rehacer | Botones de la barra de edición, `Ctrl+Z` y `Ctrl+Mayús+Z`. Hasta 50 pasos, mientras la pestaña siga abierta. Incluye los cambios de grupo: una tarjeta enviada a otra pestaña vuelve a su celda |
| Teclado | Con una tarjeta enfocada: flechas la mueven, `Mayús`+flechas cambian su tamaño, `F` la fija, `Intro` abre su menú |
| Plantillas | Menú «Esta pestaña». Reparten los anchos de todas las secciones: principal y lateral, dos mitades, tres columnas, todo apilado |
| Altura de fila | Menú «Esta pestaña». Compacta (¾), normal o amplia (1¼) respecto a la fila de la rejilla estándar |
| Columnas | Menú «Esta pestaña». 6, 8 o 12. Al cambiarlas todo conserva su proporción; con 12, una tarjeta de 2 columnas es la pequeña de siempre |
| Notas | «+ Añadir» → «Nota» crea una tarjeta de texto (500 caracteres, 50 por pestaña). Se escribe en modo edición; vacía, solo se ve ahí |
| Sección nueva | «+ Añadir» → «Sección en…» crea un grupo dentro del de la pestaña, tenga o no diseño |
| Editar una sección | El lápiz de su rótulo abre el formulario del grupo: nombre, color y estilo de mosaico |
| Widgets como secciones | Casilla del menú «Esta pestaña». Cada widget de la pestaña sale de su grupo y pasa a ser una sección propia, con su rótulo, su ancho (empieza en un tercio) y su sitio. Su altura se cambia tirando de la esquina |

Detalles:

- **Qué se guarda y dónde.** Un documento JSON por pestaña en la tabla `group_layouts` (migración `900007`): columnas, altura de fila, orden y ancho de las secciones, celda de cada tarjeta y las notas. El servidor solo comprueba que el grupo es del usuario y que el documento es un objeto JSON de 256 KB como mucho; lo que lleva dentro lo entiende la página (`frontend/lib/layout.ts`). Los cambios se guardan medio segundo después del último.
- **El tamaño de la tarjeta fuera del diseño no cambia.** `card_size` (1x1, 2x1, 2x2) sigue siendo el de la rejilla estándar y el punto de partida de una tarjeta nueva en el diseño. El contenido de la tarjeta usa el dibujo que mejor encaja en su celda: el pequeño por debajo de columna y media de las seis estándar, el grande a partir de dos filas.
- **A qué sección pertenece una tarjeta** sigue siendo su grupo. Si se mueve o se borra por otro lado, el diseño se ajusta solo: lo que ya no está pierde su celda y lo nuevo ocupa el primer hueco.
- **Pantallas estrechas** (menos de 640 px de ancho del panel): las secciones se apilan y las tarjetas se leen por filas, a una o dos columnas. No hay una segunda colocación que mantener; en esas pantallas el modo edición solo deja editar o borrar tarjetas.
- **Widgets como secciones.** El widget sigue perteneciendo a su grupo; solo cambia dónde se dibuja, así que al quitar la casilla vuelve a su sitio. En una sección de widget no cabe nada más: no se le sueltan tarjetas ni notas, y su tarjeta no se saca arrastrando.
- **Secciones con otro estilo de mosaico** (lista, chips, detalle…): empiezan en **«Fluida»**: el estilo coloca sus tarjetas solo, como en la rejilla de siempre, y cuenta sus columnas por el ancho de la sección (función 21). El botón de modo de su rótulo da la vuelta «Fluida» → «Ordenada» → «Libre» → «Fluida». En «Ordenada» y «Libre» cada tarjeta tiene su celda, como las de cualquier otra sección: se mueve, se redimensiona, se fija y se deshace igual, dibujada en su estilo. Las filas tienen la altura que pide el estilo (40 px un chip, 136 px una tarjeta de detalle, para que quepa la fila de su cuenta de acceso), no la de las tarjetas. Una tarjeta que cambia a una sección de otro estilo toma el tamaño propio de ese estilo. Al volver a «Fluida» se olvidan las celdas (se recuperan con deshacer). Los estilos que son una sola pieza —tabla, dock y destacada— solo tienen «Fluida». En «Fluida» las tarjetas reciben otras arrastradas (la tarjeta cambia de grupo y pierde su celda), se reordenan arrastrando dentro de la sección y se sueltan en otra sección del diseño o en la barra de pestañas.
- **Tableros compartidos:** quien mira un tablero ajeno ve su diseño (la lista de diseños sigue a `?board=`) y puede plegar secciones para sí, sin guardarlo.
- **Límites:** deshacer no cubre crear una sección ni borrar un widget, ni lo que se mueve desde una sección «Fluida» (esas tarjetas las arrastra el panel, no el diseño). Las notas solo viven en secciones de tarjetas. En una tarjeta baja (un chip, una fila de lista) los controles de edición ocupan sus lados y el nombre se recorta mientras se edita. En pantallas estrechas no hay arrastre: se mueve con «Mover a» del menú de la tarjeta, y ahí no hay deshacer. La vista de lista global y la vista por secciones no usan el diseño.
- Volver a la imagen del autor no rompe nada: la tabla se queda sin usar.

### 23. Organizador de pestañas y secciones

En modo edición cada grupo tiene su pestaña, también los que están dentro de otro, y con muchas divisiones la tira se hace larga. «Organizar pestañas y secciones…», en el menú «Panel» de la barra de edición, abre todas las pestañas con sus secciones en una sola pantalla, en dos vistas que hacen lo mismo:

- **Lista:** un árbol con filtro. En cada fila: nombre (se pulsa para cambiarlo), tarjetas que contiene, estilo de mosaico, pestaña a la que pertenece e «Ir».
- **Tablero:** una columna por pestaña y una ficha por sección.

| Qué | Cómo |
|---|---|
| Llevar una sección a otra pestaña | Arrastrarla sobre la pestaña (lista) o a su columna (tablero), o elegirla en el desplegable de su fila |
| Reordenar secciones | Arrastrar una sobre otra: se coloca delante |
| Reordenar pestañas | Arrastrar el asa de una sobre otra: ocupa su puesto, con sus secciones |
| Convertir una sección en pestaña | «Pestaña propia» en su desplegable, o soltarla en el hueco que aparece al final del tablero mientras se arrastra |
| Meter una pestaña dentro de otra | Su desplegable, solo si no tiene secciones dentro y no es el grupo por defecto (los grupos anidan un nivel) |
| Ir a un grupo | «Ir» cierra el organizador y abre su pestaña |
| Ver las tarjetas de una sección | Pulsar su recuento. «Tarjetas sueltas» son las de la pestaña que no están en ninguna sección; en la pestaña por defecto, también las que no tienen grupo |
| Enviar una tarjeta a otra sección | Arrastrarla sobre la sección o la pestaña de destino |
| Enviar varias a la vez | Marcar sus casillas, aunque sean de secciones distintas, y elegir destino en «Enviar a…», o arrastrar una de las marcadas: van todas |
| Buscar una tarjeta | El filtro busca también por nombre de tarjeta y abre la sección donde está |
| Crear una pestaña o una sección | «+ Pestaña» arriba; «+ Sección» en la fila o la columna de cada pestaña |

Detalles:

- No hay tablas ni rutas nuevas: usa las de grupos (`POST /groups`, `PUT /groups/:id`, `PUT /groups/reorder`), la de subgrupos y, para las tarjetas, las de servicios y widgets (una petición por tarjeta enviada). Cada movimiento se calcula en `frontend/lib/organizer.ts` como el orden nuevo de todos los grupos y, si cambia, el padre de uno.
- Los cambios se ven al momento; si el servidor rechaza uno, el panel vuelve a cargar lo que tiene el servidor.
- Los widgets que son sección propia (función 22) aparecen bajo su pestaña con la etiqueta «widget». Se ordenan desde el diseño de su pestaña, no desde aquí.
- El arrastre usa el del navegador, que no funciona con el dedo: en pantallas táctiles, la vista de lista y sus desplegables.

### 24. Barra de pestañas

Con muchas pestañas, la fila de siempre se corta y hay que desplazarla. En modo edición, el menú «Panel» de la barra de edición elige cómo se colocan:

| Opción | Qué hace |
|---|---|
| En varias filas (por defecto) | Las pestañas que no caben bajan de línea: siempre se ven todas |
| Barra lateral | Una lista a la izquierda de las tarjetas. En pantallas de menos de 1024 px se coloca arriba, en varias filas |
| Una fila | La del autor: una línea que se desplaza |

En las dos primeras:

- Cada pestaña lleva el color de su grupo, en negrita, y enseña cuántas tarjetas tiene (contando las de sus secciones).
- **En modo edición** la barra tiene dos niveles, para no mezclar grupos y secciones. Arriba, solo los grupos con pestaña propia. Las secciones del grupo abierto van aparte, en píldoras pequeñas de borde discontinuo: en una línea propia rotulada «Secciones de…», o colgando de su grupo en la barra lateral. Al elegir una sección, su grupo queda marcado como abierto. «Una fila» conserva una pestaña por grupo, todas iguales, como el autor. La elección se guarda en el navegador (`localStorage`), así que cada equipo puede tener la suya. Las pestañas se siguen reordenando y recibiendo tarjetas arrastradas igual que antes.

### 25. Barra de edición

Las funciones 22 a 24 se fueron sumando al modo edición cada una con sus botones: los del autor en la cabecera, una fila suelta encima de las pestañas, la barra del diseño libre y un lápiz y una papelera en cada pestaña. En la vista de pestañas, el modo edición tiene ahora una sola barra, encima de las pestañas, con tres menús según sobre qué actúan:

| Menú | Qué hay |
|---|---|
| «+ Añadir» | Servicio, widget, nota (solo en una pestaña con diseño libre), sección dentro de la pestaña abierta y pestaña nueva |
| «Esta pestaña» | El diseño libre de la pestaña: activarlo o, si lo tiene, plantilla, altura de fila, columnas, widgets como secciones y quitarlo. Debajo, el grupo: nombre, color y estilo de mosaico, y eliminarlo (el grupo por defecto no se elimina) |
| «Panel» | Lo que afecta a todas las pestañas: el organizador (función 23) y la colocación de la barra de pestañas (función 24) |

A su derecha, «Deshacer» y «Rehacer», y al final el botón de ayuda («?») y «Listo», siempre en el mismo sitio.

- Con una sección abierta, el segundo menú se llama «Esta sección» y edita o elimina el grupo de la sección. El diseño libre es de la pestaña: ahí el menú lo dice y no lo ofrece.
- Las pestañas ya no llevan lápiz ni papelera, ni el «+» al final de la tira: se editan desde «Esta pestaña» y se crean desde «+ Añadir». Se siguen reordenando y recibiendo tarjetas arrastradas.
- «Deshacer» y «Rehacer» son los del diseño libre (hasta 50 pasos). En una pestaña sin diseño están apagados: no hay nada que deshacer.
- Los menús se cierran al elegir, con `Esc` o al pulsar fuera. Los ajustes del diseño y la colocación de las pestañas dejan el menú abierto, para probar varios seguidos.
- **Ayuda:** la primera vez, bajo la barra aparecen cuatro pistas de cómo se mueve, se cambia de tamaño y se edita una tarjeta, distintas según la pestaña tenga diseño libre o no. «Entendido» las cierra y el navegador lo recuerda (`localStorage`); «?» las vuelve a mostrar.
- Los controles del diseño los sigue dibujando el propio diseño (`LayoutBoard`), dentro de los huecos que le deja la barra (`components/personal/EditBar.tsx`); no hay datos ni rutas nuevas.
- **Con fondo de pantalla y tarjetas desenfocadas** (Ajustes → Apariencia): cada tarjeta es entonces una capa propia y lo que va después en la página se dibuja encima de lo anterior. La barra va levantada sobre el resto (`z-30`) para que sus menús se abran por encima de la ayuda, las pestañas y las tarjetas. Los rótulos de sección y los mosaicos que van directamente sobre la página (iconos, estado, píldoras) llevan la superficie de tarjeta cuando hay fondo, como los del autor.
- **Dónde no cambia nada:** sin pestañas (agrupación desactivada o vista por secciones) y en un tablero ajeno compartido se conserva la cabecera del autor («Añadir widget», «Añadir servicio», «Listo»). En la vista de lista con pestañas la barra está, sin la parte del diseño.

### 26. Fondo con el color del grupo

Detrás de la pestaña abierta, la página lleva un degradado en diagonal hecho con el color de su grupo: una sombra profunda de ese color, el color, un color que combina con él y un final claro. Al cambiar de pestaña, los colores se funden de uno a otro en medio segundo.

- **Dónde se elige:** modo edición → «Panel» → «Fondo». Viene activado, con contraste. Es una elección de este navegador (`localStorage`, clave `nimbus-group-backdrop`), como la barra de pestañas.

| Opción | El color que acompaña al del grupo |
|---|---|
| Color del grupo, con contraste | Uno lejano en la rueda de color (135°): del violeta al ámbar, del azul al naranja, del rojo al azul. Los colores fríos acaban en uno cálido y los cálidos en uno frío; nunca rojo con verde. |
| Color del grupo, con un vecino | Uno cercano (50°): del rojo al ámbar, del azul al púrpura. |
| Solo el color del grupo | Ninguno: del tono oscuro al claro del mismo color. |
| Ninguno | Sin degradado: el fondo de pantalla de Ajustes → Apariencia, si lo hay. |

- **Qué color manda:** el del grupo de la pestaña, también mientras se mira una de sus secciones. Un grupo gris da un degradado gris. Sin pestañas (agrupación desactivada o vista por secciones) no hay degradado.
- **Tema claro y oscuro:** cada uno tiene sus cuatro colores, oscuros bajo el tema oscuro y pálidos bajo el claro, para que el texto de las tarjetas se siga leyendo. Se calculan en OKLCH (`frontend/lib/group-backdrop.ts`), donde dos colores con la misma luminosidad se ven igual de claros sea cual sea su tono.
- **Tarjetas:** si son opacas, pasan a verse translúcidas (60 %) y con desenfoque (12 px) mientras hay degradado, o no se vería. Si ya se había elegido una opacidad menor del 100 % en Ajustes → Apariencia, se respeta la elegida. Los rótulos y mosaicos que van directamente sobre la página llevan la superficie de tarjeta, igual que con un fondo de pantalla.
- **Con fondo de pantalla:** el degradado ocupa su lugar en el panel; en el resto de páginas (ajustes, métricas) sigue el fondo de pantalla.
- **Cómo está hecho:** `components/personal/GroupBackdrop.tsx` solo pone los ocho colores y el atributo `data-group-backdrop` en `<html>`, y los quita al salir del panel; `styles/globals.css` dibuja el degradado en la capa del fondo de pantalla. No hay datos ni rutas nuevas, y el contexto de tema del autor no se toca.
- **Límites:** al cargar la página el degradado aparece cuando el panel ya tiene sus grupos, no antes. No se guarda en el servidor: en otro navegador hay que elegirlo otra vez. No hay degradado por sección ni se puede escoger un segundo color a mano.

### 27. Cuentas de acceso

Para quien entra en cada servicio con un correo distinto: el panel dice con cuál. Cada cuenta es una etiqueta («Juegos»), un correo y un color. **No se guarda ninguna contraseña, ni cómo se entra**: para eso está el gestor de contraseñas.

- **Dónde se ve:**

| Tarjeta | Qué muestra |
|---|---|
| Tarjeta estándar (2x1) | El correo, con un punto del color de la cuenta, en la línea de la descripción. Toda la línea copia el correo. Sustituye a la descripción. |
| Tarjeta grande (2x2) | Lo mismo, en el sitio de la dirección web; la descripción se mantiene. |
| Estilo «Detalle» | Una fila al pie: etiqueta de la cuenta, correo en letra de ancho fijo y un botón «Copiar». |
| Tarjeta pequeña (1x1) y el resto de estilos | Nada: no hay sitio. |

- **Copiar:** el botón está dentro del enlace de la tarjeta y no lo abre. Durante segundo y medio dice «Copiado». Necesita HTTPS (o `localhost`): en una página HTTP el navegador no deja copiar y dice «No se pudo copiar». En modo edición el correo se ve pero no se pulsa, para no estorbar al mover.
- **Cuentas:** modo edición → «Panel» → «Cuentas de acceso…». Se añaden, se cambian y se quitan; al lado de cada una, cuántos servicios la usan. Al quitar una cuenta, sus servicios se quedan sin ninguna. Hasta 50.
- **Asignar:** en el mismo diálogo, «Asignar a un grupo entero» da una cuenta (o ninguna) a todos los servicios de una pestaña o sección; una pestaña incluye sus secciones. De uno en uno, en la página del servicio («Cuenta de acceso»). Por MCP, `assign_login_account` (función 20).
- **Quién las ve:** solo su dueño. La ruta devuelve siempre las cuentas de quien pregunta, así que quien mira un tablero compartido, o el invitado de la red local (función 2), no recibe los correos del dueño. Un token de API con `read:services` sí las lee: son las del dueño del token.
- **Cómo se guardan:** un documento JSON por usuario en la tabla `login_accounts` (migración `900008`), que solo leen la página y las herramientas MCP: `{"v":1,"accounts":[{"id","name","email","color"}],"services":{"<id del servicio>":"<id de la cuenta>"}}`. Lo lee con cuidado `frontend/lib/login-accounts.ts`: lo que no es una cuenta se descarta y un servicio que apunta a una cuenta que no existe se queda sin ella. Los servicios borrados se limpian del documento al guardar desde el diálogo.
- **Límites:** una cuenta por servicio. El documento se guarda entero: dos navegadores que cambian cuentas a la vez se pisan (gana el último). No se exporta con la copia de seguridad del panel del autor ni viaja en la importación. En chips, lista y los demás estilos estrechos el correo no se ve.

### Rutas nuevas de la API

| Ruta | Para qué |
|---|---|
| `GET /api/v1/services/checks`, `/tags`, `/releases` y `GET /api/v1/groups/parents`, `/layouts` | Listados para el panel. Con `?board=<id>` de un tablero compartido por otro, lo que hay en ese tablero. |
| `GET`/`PUT /api/v1/services/:id/checks` | Tipo, destino, intervalo y códigos |
| `PUT /api/v1/services/:id/maintenance`, `PUT /api/v1/services/maintenance` | Mantenimiento de uno o de todos (`{"minutes": 60}`; 0 lo termina) |
| `PUT /api/v1/services/:id/tags` | Etiquetas |
| `PUT /api/v1/services/:id/release`, `POST …/release/seen` | Repositorio seguido y «vista» |
| `PUT /api/v1/groups/:id/parent` | Subgrupo |
| `PUT`/`DELETE /api/v1/groups/:id/layout` | Guardar o quitar el diseño libre de una pestaña (el cuerpo del `PUT` es el documento) |
| `GET`/`PUT /api/v1/login-accounts` | Las cuentas de acceso de quien llama (el cuerpo del `PUT` es el documento entero) |
| `POST /api/v1/integrations/:id/actions/:action` | Ejecutar una acción (solo con sesión, no con token) |
| `GET`/`POST /api/v1/guest/session` | Acceso de invitado |

### Qué está probado y qué no

Las pruebas automáticas (GitHub Actions, con PostgreSQL de verdad para las migraciones) cubren toda la lógica. **Las integraciones solo se han probado contra servidores simulados**, escritos a partir de la documentación de cada API: Technitium, NetAlertX, What's Up Docker, Plex, Railway, n8n, FRED, Raindrop y Proxmox pueden necesitar un ajuste al conectarlas con las instancias reales. Lo mismo vale para el acceso de invitado detrás de Caddy.

Del MCP (función 20), las pruebas automáticas recorren el camino entero con un cliente MCP real y un token: herramientas, permisos y las peticiones que salen hacia la API. La API de esas pruebas es una de mentira que responde como la real; **contra la API real, en un Nimbus en marcha, no está probado** hasta desplegarlo. La configuración de Claude Desktop y de Claude Code sigue la documentación de esas herramientas y tampoco está probada aquí.

Del diseño libre (función 22), las pruebas automáticas cubren la aritmética, el guardado y el manejo con teclado y botones. Los gestos con el ratón (arrastrar, tirar de esquinas y bordes) dependen de medidas reales de pantalla: están probados a mano en Chrome con el componente y las tarjetas reales, no en GitHub Actions. Lo mismo la barra de edición (función 25): las pruebas automáticas cubren qué ofrece cada menú y qué hace; que los menús queden por encima de las pestañas y quepan en una pantalla de móvil está comprobado a mano en Chrome. Los arrastres entre secciones y hacia la barra de pestañas (los del diseño y los del panel) están comprobados en Chrome con el panel entero y un servidor simulado en memoria; las pruebas automáticas cubren a qué grupo va la tarjeta y el deshacer, no el gesto. De las cuentas de acceso (función 27), las pruebas automáticas cubren el documento, el guardado, el diálogo, las tarjetas y las herramientas MCP; que el botón de copiar no abra el servicio y que la fila quepa en la tarjeta de detalle está comprobado en Chrome con el panel entero y un servidor simulado. Del fondo con el color del grupo (función 26), las pruebas automáticas cubren los colores que se calculan y cuándo se ponen y se quitan; cómo se ve, el fundido entre pestañas y que el texto se lea, está mirado a mano en Chrome, en tema claro y oscuro.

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
