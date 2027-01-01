# Closet — AI Wardrobe, Outfit Stylist & Smart Packing List PWA

Built on the MWAP platform (`jaymart1983/homelab-ops/platform`, Go + SvelteKit 5 + PostgreSQL 16 + `@mwap/ui`).

## Core Capabilities

- **Boutique Digital Wardrobe:** Upload from camera, multi-file picker, PWA Web Share Target (`/share`), Google Photos Shared Album link, or official Google Photos Picker API.
- **Instant Cutout + On-Demand Studio Polish:** Automatic edge-aware background removal + Gemini Vision metadata auto-tagging on every import, plus 1-tap Gemini image editing ("Studio Polish") with instant variant switching (`Cutout` | `Studio Polish` | `Original`).
- **AI Outfit Stylist (`/stylist`):** Floating double-rimmed `AiChatComposer` with Gemini model switcher & voice dictation, live Open-Meteo local weather, configurable standing considerations, optional laundry/wear tracking (off by default), and interactive Outfit Cards with Save & Swap.
- **AI Smart Packing Lists (`/packing`):** Destination multi-day forecast (or seasonal outlook >14 days out), capsule checklist mapped to real wardrobe item thumbnails, day-by-day outfit schedule, packing progress bar, and follow-up chat refinements.
- **MCP Integration:** Streamable HTTP MCP endpoint (`/mcp`) with OAuth 2.1 + Personal Access Tokens for AI clients.
