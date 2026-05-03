# DarkMax IA Bot

Bot de Telegram con IA via OpenRouter. Especializado en ciberseguridad, hacking, OSINT, programación y redes. Responde en español.

## Arquitectura

```
cmd/bot/          → Punto de entrada
internal/
  config/         → Carga segura desde variables de entorno
  models/         → Tipos, constantes y helpers
  store/          → Persistencia de keys y sesiones (JSON)
  ai/             → Cliente OpenRouter con rotación key+modelo
  bot/            → Lógica del bot Telegram
    bot.go        → Bot, Run loop, helpers
    handlers.go   → Despachador de mensajes (privado + grupo)
    auth.go       → Autenticación por keymaster
    admin.go      → Comandos de administración
    wizard.go     → Wizard de creación de keys + callbacks
    menus.go      → Menús inline y formateo de texto
  logger/         → Logging estructurado con niveles
```

## Requisitos

- Go 1.25+
- Token de Telegram (via @BotFather)
- API Keys de OpenRouter

## Configuración

Copia `.env.example` a `.env` y configura:

```bash
cp .env.example .env
```

Variables requeridas:
- `TELEGRAM_BOT_TOKEN` — Token del bot de Telegram
- `OPENROUTER_KEYS` — Keys de OpenRouter separadas por coma
- `ADMIN_KEY` (opcional) — Key maestra de administración
- `AI_MODELS` (opcional) — Modelos de IA a usar

## Compilar y Ejecutar

```bash
# Cargar variables de entorno
export $(cat .env | xargs)

# Compilar
go build -o darkmax ./cmd/bot/

# Ejecutar
./darkmax
```

## Comandos

| Comando | Descripción |
|---------|-------------|
| `/start` / `/menu` | Menú principal |
| `/perfil` | Ver perfil y estado de la key |
| `/logout` | Cerrar sesión |
| `/admin` | Panel de administración |
| `/help` | Ayuda |

### Comandos Admin

| Comando | Descripción |
|---------|-------------|
| `/deletekey KEY` | Eliminar key |
| `/keyinfo KEY` | Info detallada de una key |
| `/setrank KEY user\|vip\|admin` | Cambiar rango |
| `/togglekey KEY` | Activar/desactivar key |
| `/changeadminkey NUEVA` | Cambiar admin key |
| `/listkeys` | Listar todas las keys |
| `/sessions` | Listar sesiones activas |

## Características

- Rotación automática de keys y modelos de IA
- Sistema de rangos: User, VIP, Admin
- Wizard interactivo para crear keys
- Persistencia de sesiones (sobrevive reinicios)
- Soporte para chats privados y grupos (mención/reply)
- Limpieza automática de sesiones inactivas y wizards expirados
- Rate limiting por usuario (una consulta a la vez)
