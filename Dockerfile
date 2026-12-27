FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod analytics.go main.go redis.go metrics.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /go-metrics .

FROM scratch
COPY --from=build /go-metrics /go-metrics
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/go-metrics"]

