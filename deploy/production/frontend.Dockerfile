# syntax=docker/dockerfile:1.7

ARG NODE_IMAGE=node:24-alpine@sha256:06d7adf3e0ef61a13f1d28682726366f97a15aa1888c934d3ecec86c33918b53
ARG NGINX_IMAGE=nginxinc/nginx-unprivileged:1.29-alpine@sha256:0c79d56aee561a1d81c63f00eee5fb5fe29279560cdc55e91425133104c7fbe6

FROM ${NODE_IMAGE} AS build

ENV PNPM_HOME=/pnpm
ENV PATH=${PNPM_HOME}:${PATH}
WORKDIR /app

RUN corepack enable && corepack prepare pnpm@11.25.0 --activate
RUN pnpm config set store-dir /pnpm/store

COPY --from=frontend package.json pnpm-lock.yaml ./
RUN --mount=type=cache,id=play-pair-pnpm,target=/pnpm/store \
    pnpm install --frozen-lockfile

COPY --from=frontend index.html vite.config.ts tsconfig.json tsconfig.app.json tsconfig.node.json ./
COPY --from=frontend src ./src
COPY --from=frontend public ./public
COPY --from=frontend scripts ./scripts
COPY --from=frontend contracts ./contracts
RUN pnpm api:check && pnpm build

FROM ${NGINX_IMAGE}

COPY deploy/production/nginx.conf /etc/nginx/conf.d/default.conf
COPY deploy/production/security-headers.conf /etc/nginx/snippets/play-pair-security-headers.conf
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 8080
STOPSIGNAL SIGQUIT
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD ["wget", "-q", "-T", "2", "-O", "/dev/null", "http://127.0.0.1:8080/healthz"]
