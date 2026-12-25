FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal ./internal
COPY web/embed.go ./web/
COPY web/locales ./web/locales
COPY --from=web /src/dist ./web/dist
COPY licenses ./licenses
COPY web/public/fonts/OFL.txt ./web/public/fonts/
COPY --from=web /src/node_modules/vue/LICENSE ./web/node_modules/vue/
ARG TARGETOS TARGETARCH
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
# The app serves this file at /licenses.txt
RUN sh licenses/collect.sh > web/dist/licenses.txt
RUN go build -trimpath -ldflags="-s -w" -o /immichupload . \
  && mkdir /data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build --chown=1000:1000 /data /data
COPY --from=build /immichupload /usr/local/bin/immichupload
ENV PATH=/usr/local/bin DATA_DIR=/data PORT=8080
USER 1000:1000
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["immichupload", "healthcheck"]
ENTRYPOINT ["immichupload"]
