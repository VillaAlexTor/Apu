// Only the local development server and the disposable Compose project.
export const compose = process.env.APU_E2E_COMPOSE === "true";
export const site = compose ? "http://127.0.0.1:13107" : "http://127.0.0.1:3101";
export const api = compose ? "http://127.0.0.1:18187/api/v1" : "http://127.0.0.1:8181/api/v1";
