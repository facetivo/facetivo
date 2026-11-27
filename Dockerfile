# Three images: the API, and one per front end. Separate because each app owns the root of its host,
# and because the console belongs on a network the workbench has no business in.
#
#   docker build --target api|admin|workbench .

# Builder stages run on the build platform: their output is the same on every architecture, so the
# second one costs a base image pull and nothing else.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web

WORKDIR /app

COPY package.json package-lock.json ./
COPY apps/admin/package.json apps/admin/
COPY apps/workbench/package.json apps/workbench/
COPY packages/console/package.json packages/console/
RUN npm ci

COPY tsconfig.node.json ./
COPY apps apps
COPY packages packages
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS api-build

ARG TARGETARCH
WORKDIR /src

COPY server/go.mod server/go.sum ./
RUN go mod download

COPY server .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/facetivo-api ./cmd/api

FROM alpine:3.22 AS api

# The zone database: a `timestamptz` is read in a named zone, and the names a dataset may declare
# are the ones this directory holds. Alpine ships without it.
RUN apk add --no-cache tzdata

COPY --from=api-build /out/facetivo-api /usr/local/bin/facetivo-api

# Numeric: a command here would have to run on the target architecture.
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/facetivo-api"]

FROM nginx:alpine AS admin

ENV API_UPSTREAM=http://api:8080
COPY deploy/nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY deploy/nginx/empty.conf /etc/nginx/conf.d/default.conf
COPY --from=web /app/apps/admin/dist /usr/share/nginx/html
EXPOSE 8080

FROM nginx:alpine AS workbench

ENV API_UPSTREAM=http://api:8080
COPY deploy/nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY deploy/nginx/empty.conf /etc/nginx/conf.d/default.conf
COPY --from=web /app/apps/workbench/dist /usr/share/nginx/html
EXPOSE 8080
