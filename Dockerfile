FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src
COPY src/web/package.json src/web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY src/web ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY src/app ./src/app
COPY src/web/embed.go ./src/web/
COPY src/web/locales ./src/web/locales
COPY --from=web /src/dist ./src/web/dist
COPY licenses ./licenses
COPY src/web/public/fonts/OFL.txt ./src/web/public/fonts/
COPY --from=web /src/node_modules/vue/LICENSE ./src/web/node_modules/vue/
ARG TARGETOS TARGETARCH VERSION=dev
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
# The app serves this file at /licenses.txt
RUN sh licenses/collect.sh > src/web/dist/licenses.txt
RUN go build -trimpath -ldflags="-s -w -X github.com/GIT-DMU/ImmichUpload/src/app.Version=$VERSION" -o /immichupload . \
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
