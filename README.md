<p align="center">
  <img src="./assets/banner.svg" alt="PinLens Banner" width="100%" />
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Next.js-15_React_19-F59E0B?style=flat-square&logo=nextdotjs&logoColor=0A0907" alt="Next.js" />
  <img src="https://img.shields.io/badge/Go-fsnotify_+_WS-17130B?style=flat-square&logo=go&logoColor=F59E0B" alt="Go" />
  <img src="https://img.shields.io/badge/PostgreSQL-17-17130B?style=flat-square&logo=postgresql&logoColor=F59E0B" alt="PostgreSQL" />
</p>

---

### El problema
En peritajes de seguros (diagramas de vehículos), avances de obra (planos arquitectónicos) o auditorías de almacenes, se acumulan cientos de fotos en carpetas sin contexto espacial ni forma rápida de comparar cómo estaba un mismo punto hace meses.

### Qué resuelve PinLens
**PinLens** vigila una carpeta o flujo de carga en tiempo real (`fsnotify`), procesa miniaturas en paralelo en Go, notifica por WebSocket a la interfaz en Next.js y permite **anclar cada fotografía a coordenadas normalizadas `(0..1, 0..1)`** sobre cualquier plano 2D con historial comparativo por punto.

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

### Capacidades clave
- **Coordenadas independientes de resolución:** Pines normalizados `(0.0..1.0)` adaptables a cualquier pantalla o zoom.
- **Ingesta en vivo:** Detección instantánea de nuevas imágenes sin recargar la página.
- **Comparación temporal:** Historial de capturas por pin para visualizar evolución (*antes / después*).

---

## Estructura del proyecto

```text
pinlens/
├─ server/               # Backend Go: watcher, worker pool y WebSocket hub
├─ migrations/           # Esquema espacial en PostgreSQL 17
├─ web/                  # Canvas 2D interactivo en Next.js 15 + React 19
├─ assets/               # Identidad visual
└─ docker-compose.yml    # PostgreSQL 17
```

## Inicio rápido

```bash
# 1. Levantar PostgreSQL 17
docker compose up -d

# 2. Iniciar servidor Go
cd server && go run ./cmd/server

# 3. Iniciar Frontend Next.js
cd web && pnpm install && pnpm dev
```
