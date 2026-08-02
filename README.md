# LinkPulse

LinkPulse is a lightweight, self-hosted uptime monitor written in Go. It checks websites and API endpoints on a schedule and presents availability, response time, recent history, and incidents in a focused dashboard.

![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?logo=go&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-bafc52)

## Features

- Scheduled HTTP/HTTPS monitoring
- Manual checks from the dashboard
- Response-time history and uptime percentage
- Local JSON persistence with atomic writes
- Responsive, dependency-free frontend
- Graceful shutdown and configurable timeouts
- Multi-stage Docker image
- REST API and automated tests

## Quick start

```bash
go run .
```

Open `http://localhost:8080`.

### Docker

```bash
docker build -t linkpulse .
docker run -p 8080:8080 -v linkpulse-data:/data linkpulse
```

## Configuration

| Variable | Default | Description |
|---|---:|---|
| `PORT` | `8080` | HTTP server port |
| `DATA_PATH` | `data/linkpulse.json` | Persistence file |

## API

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/api/monitors` | List monitors and history |
| `POST` | `/api/monitors` | Create a monitor |
| `POST` | `/api/monitors/{id}/check` | Run an immediate check |
| `DELETE` | `/api/monitors/{id}` | Delete a monitor |

Example:

```bash
curl -X POST http://localhost:8080/api/monitors \
  -H "Content-Type: application/json" \
  -d '{"name":"Example","url":"https://example.com","intervalSeconds":60}'
```

## Development

```bash
go test ./...
go vet ./...
go build ./...
```

## Roadmap

- Email and webhook alerts
- SSL certificate expiration checks
- Public status pages
- PostgreSQL storage option
- Prometheus metrics

## License

MIT
