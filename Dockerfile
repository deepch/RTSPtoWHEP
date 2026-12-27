FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH TARGETVARIANT
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -trimpath -ldflags "-s -w" -o /rtsptowhep .

FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=build /rtsptowhep /app/rtsptowhep
COPY config.json /app/config.json
EXPOSE 8083
ENTRYPOINT ["/app/rtsptowhep"]
CMD ["-config", "/app/config.json"]
