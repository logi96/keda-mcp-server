# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

**KEDA MCP Server** - A Model Context Protocol server that enables zero scaling for Kubernetes applications using KEDA (Kubernetes Event-Driven Autoscaler) with intelligent container-aware graceful termination via mutating admission webhooks.

**Core Value**: Saves up to 95% infrastructure costs by scaling applications to 0 replicas during idle periods while maintaining responsive scale-up (10-30s).

**Tech Stack**: Go 1.22+, Kubernetes client-go v0.29, KEDA 2.16.0, Docker, MCP (Model Context Protocol)

## Architecture

### Project Structure
```
keda/
├── cmd/server/          # Main MCP server entry point
├── internal/
│   ├── mcp/            # MCP protocol implementation & tool handlers
│   ├── webhook/        # Mutating webhook & container intelligence
│   ├── keda/           # KEDA management operations
│   ├── config/         # Configuration management
│   └── autoscaler/     # Autoscaling logic
├── pkg/k8s/            # Kubernetes client utilities
├── test/               # Integration & E2E tests
└── config/             # YAML configurations
```

### Key Components
- **MCP Server** (`internal/mcp/server.go`): Handles MCP protocol, exposes KEDA management tools
- **Webhook Server** (`internal/webhook/`): Mutating admission controller for graceful termination
- **Container Intelligence**: Detects 8 server types (Nginx, Apache, Node.js, JVM, Python, PHP, Tomcat, mixed)
- **KEDA Manager** (`internal/keda/`): Manages KEDA installation, scaling configurations

## Essential Development Commands

### Build & Run
```bash
# Build the server
GOWORK=off go build -o keda-mcp-server ./cmd/server

# Run locally
./keda-mcp-server

# Run with specific config
./keda-mcp-server --config config.yaml
```

### Testing (REQUIRED before commits)
```bash
# Run all unit tests
go test ./...

# Run integration tests
./test_webhook_integration.sh

# Run E2E tests  
./run_e2e_tests.sh

# Test container intelligence
go test ./internal/webhook -v -run TestContainerIntelligence

# Benchmark performance
go test ./internal/webhook -bench=BenchmarkContainerDetection -run=^$ -benchmem
```

### Code Quality (REQUIRED before commits)
```bash
# Format code
go fmt ./...

# Vet for issues
go vet ./...

# Clean dependencies
go mod tidy
```

## Code Conventions

### Go Standards
- **Naming**: PascalCase for exports, camelCase for private, snake_case for files
- **Structure**: `cmd/` for binaries, `internal/` for private code, `pkg/` for public APIs
- **Testing**: Use testify/assert, table-driven tests, *_test.go alongside implementations
- **Errors**: Return as last value, use fmt.Errorf with %w for wrapping

### Project-Specific Patterns
- **Container Detection**: Pattern matching in `internal/webhook/container_intelligence.go`
- **MCP Tools**: Register in `(*MCPServer).registerTools()`, implement as handle* methods
- **Webhook Logic**: Pod mutation in `internal/webhook/server.go`
- **Config Loading**: YAML with environment overrides via `internal/config/`

## MCP Tools Implementation

Tools are defined in `internal/mcp/server.go`. Each tool follows this pattern:
1. Define request struct (e.g., `ApplyRequest`)
2. Implement handler method (e.g., `handleApply`)
3. Register in `registerTools()`

Available tools:
- `keda_install`: Install KEDA and HTTP add-on
- `keda_apply`: Apply zero scaling to deployments
- `keda_status`: Check KEDA health
- `webhook_validate`: Validate webhook configuration
- `webhook_deploy`: Deploy webhook server

## Container Intelligence

Server detection logic in `internal/webhook/container_intelligence.go`:
- **Detection**: Image name pattern matching
- **Graceful Shutdown**: Server-specific termination commands
- **Performance Target**: <100ms for 1000 images (currently 5.16ms)
- **Fallback**: Generic SIGTERM for unknown containers

## Configuration

Main config file: `keda/config.yaml`
```yaml
mcp:
  transport: stdio    # or "http"
  port: 3333
keda:
  namespace: keda-system
  scaling:
    defaultMinReplicas: 0
    defaultMaxReplicas: 10
webhook:
  enabled: false
  port: 9443
```

Environment overrides supported for all config values.

## Testing Strategy

1. **Unit Tests**: Core logic in `internal/*/`
2. **Integration Tests**: `test_webhook_integration.sh` - 21 comprehensive tests
3. **E2E Tests**: `run_e2e_tests.sh` - Full workflow validation
4. **Benchmarks**: Performance validation for container detection

Test coverage includes:
- All 8 server types for container intelligence
- Webhook pod mutation
- MCP tool operations
- KEDA scaling scenarios

## Deployment

### Local Development
```bash
# Build and run
go build -o keda-mcp-server ./cmd/server
./keda-mcp-server
```

### Kubernetes Deployment
```bash
# Build Docker image
docker build -t keda-mcp-server:latest .

# Deploy to cluster
kubectl apply -f webhook-server-deployment.yaml

# Check status
kubectl get pods -n keda-system
kubectl logs -n keda-system deployment/keda-mcp-server
```

### Certificate Management
- Uses cert-manager for automatic TLS certificate rotation
- Certificates stored in `webhook-server-certs` secret
- Configure via `cert-manager-certificate.yaml`

## Common Tasks

### Adding a New MCP Tool
1. Define request struct in `internal/mcp/server.go`
2. Implement handler method
3. Register in `registerTools()`
4. Add tests in `internal/mcp/server_test.go`
5. Update README.md documentation

### Adding Container Type Support
1. Add detection pattern in `internal/webhook/container_intelligence.go`
2. Define graceful shutdown command
3. Add test cases in `container_intelligence_test.go`
4. Run benchmark to verify performance

### Debugging Webhook Issues
1. Check webhook logs: `kubectl logs -n keda-system deployment/keda-mcp-server`
2. Verify certificates: `./webhook-certs.sh`
3. Test mutation: `kubectl apply -f test-nginx-pod.yaml`
4. Check webhook configuration: `kubectl get mutatingwebhookconfigurations`

## Performance Requirements

- **Container Detection**: <100ms for 1000 images (current: 5.16ms)
- **Webhook Response**: <50ms per pod mutation
- **Scale to Zero**: 60-180s after last request
- **Scale from Zero**: 10-30s cold start
- **Test Success Rate**: 100% (21/21 tests must pass)