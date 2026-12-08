FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/erp-server ./cmd/server

FROM gcr.io/distroless/static-debian12
COPY --from=build /out/erp-server /erp-server
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/erp-server"]
