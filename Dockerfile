FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -ldflags="-s -w" -o /slashokane .

FROM scratch
COPY --from=build /slashokane /slashokane
ENV ADDR=:8080 DB_PATH=/data/ledger.db CURRENCY=RUB TZ=Europe/Moscow
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/slashokane"]
