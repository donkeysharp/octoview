FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/octoview ./cmd/octoview && mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/octoview /usr/local/bin/octoview
# A new volume mounted here takes over this owner.
COPY --from=build --chown=nonroot:nonroot /out/data /data
WORKDIR /data
EXPOSE 8080
ENTRYPOINT ["octoview"]
CMD ["serve"]
