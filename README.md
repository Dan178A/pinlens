<p align="center">
  <img src="./assets/banner.svg" alt="PinLens Banner" width="100%" />
</p>

<p align="center">
  <a href="https://github.com/Dan178A/pinlens/actions/workflows/ci.yml"><img src="https://github.com/Dan178A/pinlens/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <img src="https://img.shields.io/badge/Next.js-15_React_19-F59E0B?style=flat-square&logo=nextdotjs&logoColor=0A0907" alt="Next.js" />
  <img src="https://img.shields.io/badge/Go-fsnotify_+_WS-17130B?style=flat-square&logo=go&logoColor=F59E0B" alt="Go" />
  <img src="https://img.shields.io/badge/PostgreSQL-17-17130B?style=flat-square&logo=postgresql&logoColor=F59E0B" alt="PostgreSQL" />
</p>

---

### El problema

En peritajes de seguros (diagramas de vehículos), avances de obra (planos arquitectónicos) o auditorías de almacenes se acumulan cientos de fotos en carpetas sin contexto espacial ni forma rápida de comparar cómo estaba un mismo punto hace meses.

### Qué resuelve PinLens

**PinLens** vigila una carpeta o un flujo de subida, procesa las imágenes en paralelo en Go, notifica por WebSocket a la interfaz en Next.js y permite **anclar cada fotografía a coordenadas normalizadas `(0..1, 0..1)`** sobre cualquier plano 2D con historial comparativo por punto.

---

## Capacidades implementadas

- **Coordenadas independientes de la resolución:** cada pin guarda `norm_x` y `norm_y` como fracción del ancho y alto del plano. La API rechaza con `400` cualquier valor fuera de `0.0..1.0`; nunca recorta en silencio. La base de datos impone el mismo rango con `CHECK`.
- **Ingesta no bloqueante:** las subidas multipart responden `202 Accepted` y se procesan en un *worker pool* configurable. Cada worker lee EXIF (fecha, GPS, orientación), aplica la orientación y genera miniaturas JPEG y WebP en Go puro, sin CGO.
- **Vigilancia de carpeta:** `fsnotify` con barrido inicial, subdirectorios, y espera de escrituras estables para no ingerir archivos a medio escribir.
- **Historial inmutable:** cada foto de un pin crea una fila nueva con su `captured_at`. Un disparador de PostgreSQL prohíbe `UPDATE` sobre `photo_capture`, de modo que las capturas solo se añaden; desaparecen únicamente al borrar su pin o su plano (borrado en cascada).
- **Eventos en vivo:** hub WebSocket con registro/desregistro limpio. Eventos `photo_ready`, `photo_failed`, `pin_created`, `pin_updated`, `pin_deleted` y `blueprint_updated`.
- **Canvas 2D interactivo:** plano SVG con retícula, zoom con rueda anclado al cursor, pan por arrastre y pines clicables. Conversión pantalla→normalizado correcta con cualquier zoom, pan o tamaño de ventana.
- **Interpolación lineal:** elige dos pines, mueve `t` y el marcador recorre la recta que los une; permite crear un pin en el punto interpolado.
- **Visor comparativo:** dos capturas del mismo pin lado a lado, ordenadas por `captured_at`, para ver el antes y el después.

---

## Arquitectura

```mermaid
flowchart LR
  CAM[Carpeta / Upload] -->|fsnotify / HTTP| GO[Go Server]
  GO --> WP[Worker Pool: EXIF + Thumbnails]
  WP --> PG[(PostgreSQL 17)]
  WP --> WS[WebSocket Hub]
  WS <-->|Live Updates| WEB[Next.js 15 - BlueprintCanvas]
  WEB -->|REST| GO
```

```text
pinlens/
├─ server/
│  ├─ cmd/server/          # Arranque de API, WebSocket, watcher e ingesta
│  ├─ cmd/migrate/         # Migrador idempotente con schema_migration
│  └─ internal/
│     ├─ api/              # Router chi, validación y handlers
│     ├─ hub/              # Hub WebSocket
│     ├─ imaging/          # EXIF, orientación y miniaturas JPEG/WebP
│     ├─ ingest/           # Cola acotada y worker pool
│     ├─ watcher/          # fsnotify con estabilidad de escritura
│     ├─ store/            # Contratos + implementación PostgreSQL y memoria
│     ├─ db/               # Pool pgx y migraciones
│     └─ inttest/          # Utilidades de integración
├─ migrations/             # Esquema espacial (blueprint, spatial_pin, photo_capture)
├─ web/
│  └─ src/
│     ├─ app/              # Página Next.js 15
│     ├─ components/       # Canvas, editor de pin, comparador, interpolación
│     └─ lib/              # Lógica pura (geometría, historial), API y WebSocket
├─ assets/                 # Identidad visual
├─ .github/workflows/ci.yml
└─ docker-compose.yml      # PostgreSQL 17 parametrizado
```

**Stack:** Go 1.23 · `chi` · `fsnotify` · `gorilla/websocket` · `pgx` · PostgreSQL 17 · Next.js 15 · React 19 · TypeScript · Tailwind CSS v4 · Vitest.

---

## Inicio rápido

Requisitos: Docker, Go 1.23 o superior, Node 20 o superior y pnpm 9.

```bash
# 1. Configurar el entorno (crea .env local, git-ignored)
cp .env.example .env

# 2. Levantar PostgreSQL 17 (publicado en el host en 5434)
docker compose up -d

# 3. Arrancar la API (aplica migraciones al iniciar y escucha en 8186)
cd server
go run ./cmd/server

# 4. En otra terminal, arrancar el frontend (http://localhost:3106)
cd web
pnpm install
pnpm dev
```

Si prefieres aplicar las migraciones a mano antes de arrancar el servidor:

```bash
cd server
go run ./cmd/migrate
```

> Los scripts de `migrations/` solo se ejecutan en el contenedor cuando el volumen está vacío. Tras cambiar el esquema, recrea el volumen con `docker compose down -v && docker compose up -d` o aplica el SQL con `docker compose exec -T postgres psql -U pinlens -d pinlens -v ON_ERROR_STOP=1 -f - < migrations/001_spatial.sql`.

---

## Variables de entorno

Todas se documentan en `.env.example`. No hay credenciales en el código: el `docker-compose.yml` interpola las variables y aborta si falta `POSTGRES_PASSWORD`.

| Variable | Por defecto | Uso |
| --- | --- | --- |
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` | `pinlens` / obligatoria / `pinlens` | Contenedor PostgreSQL |
| `POSTGRES_PORT` | `5434` | Puerto publicado en el host |
| `PORT` | `8186` | Puerto HTTP de la API y WebSocket |
| `DATABASE_URL` | — | Conexión de la aplicación |
| `MIGRATE_ON_START` | `true` | Aplica migraciones al arrancar |
| `DATA_DIR` | `../data` | Capturas, miniaturas y temporales |
| `WATCH_DIR` | vacío | Carpeta vigilada; vacío desactiva la vigilancia |
| `WATCH_DEFAULT_PIN_ID` | vacío | Pin para archivos sueltos sin subcarpeta de pin |
| `WORKERS` | nº de CPUs (2–16) | Tamaño del worker pool |
| `QUEUE_SIZE` | `256` | Capacidad de la cola (responde 503 si se llena) |
| `THUMB_MAX_SIZE` | `320` | Lado mayor de la miniatura; nunca amplía |
| `MAX_IMAGE_MEGAPIXELS` | `60` | Límite de píxeles de la imagen origen |
| `CORS_ALLOWED_ORIGINS` | `http://localhost:3106,http://127.0.0.1:3106` | Orígenes del navegador |
| `NEXT_PUBLIC_API_URL` | `http://localhost:8186` | URL de la API para el frontend |
| `TEST_DATABASE_ADMIN_URL` / `TEST_DATABASE_APP_URL` | — | Pruebas de integración (se omiten si faltan) |

---

## API REST

| Método | Ruta | Descripción |
| --- | --- | --- |
| `GET` | `/health` | Estado del servicio |
| `GET` / `POST` | `/api/blueprints` | Listar / crear planos (`width_px`, `height_px` > 0) |
| `GET` / `PATCH` / `DELETE` | `/api/blueprints/{id}` | Leer / editar / borrar plano (cascada) |
| `GET` / `POST` | `/api/blueprints/{id}/pins` | Listar / crear pines normalizados |
| `GET` / `PATCH` / `DELETE` | `/api/pins/{id}` | Leer / editar / borrar pin |
| `GET` | `/api/pins/{id}/captures` | Historial ordenado por `captured_at` |
| `GET` | `/api/pins/{id}/history` | Alias del historial |
| `POST` | `/api/pins/{id}/captures` | Subida multipart (campo `photo`), responde `202` |
| `POST` | `/api/uploads` | Subida multipart con `pin_id` y `photo` |
| `GET` | `/api/captures/{id}` | Leer una captura |
| `GET` | `/ws` | WebSocket de eventos |
| `GET` | `/media/...` | Miniaturas y capturas servidas desde `DATA_DIR` |

Ejemplo de creación de un pin:

```bash
curl -X POST http://localhost:8186/api/blueprints/$BLUEPRINT_ID/pins \
  -H 'Content-Type: application/json' \
  -d '{"label":"Fisura en columna","norm_x":0.42,"norm_y":0.73,"category":"damage"}'
```

---

## Modelo de datos

- `blueprint`: plano base con `width_px`/`height_px` y `image_path`. Es la referencia de aspect ratio; las posiciones nunca se guardan en píxeles de pantalla.
- `spatial_pin`: pin con `label`, `category` y `norm_x`/`norm_y` con `CHECK` de rango `0..1`.
- `photo_capture`: historial de solo adjuntar. `captured_at` procede del EXIF o del momento de ingesta. `seq` desempata capturas con la misma fecha. Un disparador rechaza cualquier `UPDATE`.

La orientación EXIF (1–8) se aplica a la miniatura y se conserva en la fila. La fecha EXIF se interpreta como hora de pared en UTC (EXIF no incluye zona horaria).

---

## Pruebas y verificación

```bash
# Servidor: unitarias + integración real con PostgreSQL
cd server
go vet ./...
go test ./... -count=1

# Frontend
cd web
pnpm lint
pnpm typecheck
pnpm test
pnpm build
```

- **47 funciones de prueba en Go.** Las de integración usan `TEST_DATABASE_ADMIN_URL` y `TEST_DATABASE_APP_URL`; si faltan, se omiten de forma visible con `t.Skip`. Cubren CRUD, rechazo de coordenadas fuera de rango, miniaturas decodificables desde imágenes sintéticas (incluido 1×1), EXIF, worker pool en paralelo sin pérdidas, watcher con escrituras parciales, hub con cliente WebSocket real, migrador idempotente e historial inmutable contra PostgreSQL.
- **20 casos de prueba en Vitest** sobre la lógica pura: ida y vuelta pantalla↔normalizado bajo distintos zoom/pan/tamaño, ancla del zoom, clamp, interpolación con `t` y orden del historial por `captured_at` con desempate por `seq`.

### CI

`.github/workflows/ci.yml` se ejecuta en cada push a `main` y en pull requests:

- **Servidor:** `gofmt`, `go vet`, `go build`, migraciones y `go test ./... -race` contra un servicio `postgres:17-alpine`.
- **Web:** `pnpm install --frozen-lockfile`, `pnpm lint`, `pnpm typecheck`, `pnpm test` y `pnpm build` con Node 24 y pnpm 9.

---

## Limitaciones conocidas

- El frontend dibuja un plano sintético con retícula y título. `image_path` se almacena, pero todavía no se carga una imagen real de plano en el canvas.
- La autenticación y la autorización quedan fuera del alcance de esta versión: la API está pensada para un despliegue de confianza detrás de la red local.
- La vigilancia cubre un único árbol de directorios (`WATCH_DIR`). El pin de un archivo se deduce del nombre de su subcarpeta (UUID) o de `WATCH_DEFAULT_PIN_ID`.
- Las miniaturas WebP se codifican en modo sin pérdida con `nativewebp`; el JPEG usa calidad 85.

---

## Datos sintéticos

Todas las pruebas generan imágenes sintéticas en memoria o en directorios temporales. El repositorio no contiene fotografías reales ni datos personales.
