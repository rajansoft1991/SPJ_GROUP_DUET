# SPJ_GROUP_DUET web app on Node 22.24.0, the release in .nvmrc (docs/TOOLCHAIN.md). Built by deploy/docker-compose.yml; see "Server setup" in README.md.
FROM node:22.24.0-alpine AS deps
WORKDIR /app
# The version check (scripts/check-node.mjs, .nvmrc) runs before npm ci installs anything.
COPY package.json package-lock.json .npmrc .nvmrc ./
COPY scripts/check-node.mjs ./scripts/
RUN npm ci

FROM node:22.24.0-alpine AS build
WORKDIR /app
# Where the web app forwards /api/* to. Fixed when the image is built.
ARG API_URL=http://api:8080
ENV API_URL=$API_URL NEXT_STANDALONE=1 NEXT_TELEMETRY_DISABLED=1
COPY --from=deps /app/node_modules ./node_modules
COPY . .
RUN npm run build

FROM node:22.24.0-alpine
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 PORT=3000 HOSTNAME=0.0.0.0
RUN adduser -D -H -u 10001 app
COPY --from=build /app/public ./public
COPY --from=build --chown=app /app/.next/standalone ./
COPY --from=build --chown=app /app/.next/static ./.next/static
USER app
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s \
  CMD wget -qO- http://127.0.0.1:3000/login >/dev/null || exit 1
CMD ["node", "server.js"]
