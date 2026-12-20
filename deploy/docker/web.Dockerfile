# The image of the dashboard: the built files served by nginx without root, which also forwards the
# API and Hydra (ADR-0139). Build it with `make images`. The bases are pinned by digest and updated
# by hand (ADR-0073).

# node:24.24.0-alpine
FROM node:24.24.0-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS build
WORKDIR /web
RUN npm install --global pnpm@12.30.1
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web ./
RUN pnpm run build

# nginxinc/nginx-unprivileged:1.30.6-alpine
FROM nginxinc/nginx-unprivileged:1.30.6-alpine@sha256:f5116ed4606f3eb015dd4a8e28cb9b351476dc0ad4bc6e9f93b19cec130cdf03
# The addresses of the API and of Hydra come from AION_WEB_API_URL and AION_WEB_HYDRA_URL, without
# a path; nginx does not start without them.
COPY web/nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY web/nginx/proxy.conf /etc/nginx/aion-proxy.conf
COPY --from=build /web/dist /usr/share/nginx/html
USER 101
EXPOSE 8080
HEALTHCHECK CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
