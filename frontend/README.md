# Mattermost Manager frontend

Vue 3 + TypeScript + Vite SPA served from the origin root.

- `npm run dev` starts Vite on port 5173.
- `npm run build`, `npm run typecheck`, `npm run lint`, and `npm test` verify the app.
- The development proxy forwards `/api` to `http://127.0.0.1:8081`.
- Docker serves the built SPA at `http://localhost:8082/` and proxies `/api` to Go.
