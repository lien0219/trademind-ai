# Admin — build with pnpm workspace, serve dist with nginx (proxies /api /static to backend).
FROM node:25-bookworm AS builder

WORKDIR /workspace

RUN npm install --global pnpm@10.34.6

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc ./
COPY deploy/IMAGE_VERSION ./deploy/
COPY admin ./admin
COPY collector ./collector
COPY scripts/patch-pro-field-antd-select.mjs ./scripts/

RUN pnpm install --frozen-lockfile

RUN pnpm --filter @trademind/admin build

FROM nginx:1.31.11-alpine AS runtime

# Apply upstream Alpine security updates before serving the static admin bundle.
# Fail the build if the repository lacks the fixes required by the image gate.
RUN apk upgrade --no-cache \
    && apk add --no-cache --upgrade \
        'brotli-libs>=1.2.1-r0' \
        'curl>=8.23.0-r0' \
        'libcurl>=8.23.0-r0' \
        'busybox>=1.37.0-r32' \
        'busybox-binsh>=1.37.0-r32' \
        'ssl_client>=1.37.0-r32' \
        'libcrypto3>=3.5.10-r0' \
        'libssl3>=3.5.10-r0' \
        libexpat libx11

COPY admin/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=builder /workspace/admin/dist /usr/share/nginx/html

EXPOSE 80
