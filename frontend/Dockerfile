# Base images pinned by multi-arch index digest. Bump the node tag together
# with frontend/.nvmrc.
FROM node:26.15.0-alpine3.25@sha256:86e5f875d14818ce8131f24a3e8936c20694140045b8f03b645e60534852424e AS build
WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY . .

ARG VITE_API_URL=
ENV VITE_API_URL=$VITE_API_URL

RUN npm run build

FROM nginx:1.30.9-alpine-slim@sha256:2192246648c6f5e77d39051cc572201eca0eb006a4bad0347eeab4768415b682

# Temporary: CVE-2026-140044. The pinned 1.30.9-alpine-slim digest still ships
# busybox, busybox-binsh and ssl_client 1.37.0-r31; the fix is r32 in the
# Alpine 3.24 index. Only these three packages are upgraded, with no apk cache
# left behind. Remove this once a re-pinned base digest ships r32 (trivy is
# clean either way then, so check with apk list -I in the base image).
# busybox wget (part of the image) serves the healthcheck. nginx.conf has no
# error_page, so the stock 50x.html is dropped with the default server.
RUN apk upgrade --no-cache busybox busybox-binsh ssl_client \
	&& rm -f /etc/nginx/conf.d/default.conf /usr/share/nginx/html/50x.html

# The CSP connect-src needs the API origin when the API is cross-origin
# (Compose: VITE_API_URL=http://localhost:8080). Empty means same-origin
# (k8s), and 'self' is enough. Anything but a plain http(s) origin (no path,
# no trailing slash, no quotes) fails the build, so it cannot break or widen
# the header. nginx -t runs as root here, so the files it creates under /tmp
# are removed for the nginx user. DL4006 (pipefail) does not apply: the only
# pipe feeds a variable from printf into grep, and grep's status is the one
# checked.
ARG VITE_API_URL=
COPY nginx.conf /etc/nginx/nginx.conf
# hadolint ignore=DL4006
RUN set -eu; \
	api_origin=""; \
	if [ -n "$VITE_API_URL" ]; then \
		if ! printf '%s\n' "$VITE_API_URL" | grep -Eqx 'https?://([A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*|\[[0-9A-Fa-f:.]+\])(:[0-9]{1,5})?'; then \
			echo "VITE_API_URL must be a plain http(s) origin like http://localhost:8080, got: $VITE_API_URL" >&2; \
			exit 1; \
		fi; \
		api_origin=" $VITE_API_URL"; \
	fi; \
	sed -i "s|__API_ORIGIN__|$api_origin|" /etc/nginx/nginx.conf; \
	if grep -q "__API_ORIGIN__" /etc/nginx/nginx.conf; then exit 1; fi; \
	nginx -t; \
	rm -rf /tmp/nginx.pid /tmp/*_temp
# The SPA stays root-owned: the nginx user (uid 101) can read it but not
# overwrite it.
COPY --from=build /app/dist /usr/share/nginx/html

USER nginx

EXPOSE 8080

# Shell form on purpose (DL3025): "|| exit 1" maps any wget failure to the
# unhealthy status 1, since Docker reserves exit code 2.
# hadolint ignore=DL3025
HEALTHCHECK CMD wget -q -T 3 --spider http://127.0.0.1:8080/ || exit 1

CMD ["nginx", "-g", "daemon off;"]
