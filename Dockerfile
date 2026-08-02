FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /linkpulse .

FROM alpine:3.22
RUN adduser -D -H -u 10001 app && mkdir /data && chown app:app /data
COPY --from=build /linkpulse /usr/local/bin/linkpulse
USER app
ENV PORT=8080 DATA_PATH=/data/linkpulse.json
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["linkpulse"]
