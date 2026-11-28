FROM golang:1.25-bookworm AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -p 4 -trimpath -o /out/energy ./cmd/server

FROM node:24-alpine AS frontend
WORKDIR /project/frontend
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM alpine:3.22
WORKDIR /opt/energy
COPY --from=backend /out/energy /usr/local/bin/energy
COPY --from=frontend /project/frontend/dist ./web
COPY data/water.sql data/comparisons.json ./data/
COPY postcode_energy_synthetic.zip ./
ENV REGISTRY_ARCHIVE=/opt/energy/postcode_energy_synthetic.zip
EXPOSE 8080
CMD ["energy"]
