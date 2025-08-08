// internal/webhook/container_types.go - Container type detection and management

package webhook

import (
	"strings"
)

// ServerType represents different types of application servers
type ServerType int

const (
	ServerTypeUnknown ServerType = iota
	ServerTypeNginx
	ServerTypeApache
	ServerTypeTomcat
	ServerTypeNodeJS
	ServerTypePython
	ServerTypePHP
	ServerTypeGo
	ServerTypeJVM
	ServerTypeDatabase
	ServerTypeMessageQueue
)

// String returns the string representation of ServerType
func (st ServerType) String() string {
	switch st {
	case ServerTypeNginx:
		return "nginx"
	case ServerTypeApache:
		return "apache"
	case ServerTypeTomcat:
		return "tomcat"
	case ServerTypeNodeJS:
		return "nodejs"
	case ServerTypePython:
		return "python"
	case ServerTypePHP:
		return "php"
	case ServerTypeGo:
		return "go"
	case ServerTypeJVM:
		return "jvm"
	case ServerTypeDatabase:
		return "database"
	case ServerTypeMessageQueue:
		return "messagequeue"
	default:
		return "unknown"
	}
}

// ServerDetectionRule represents a rule for detecting server types
type ServerDetectionRule struct {
	ServerType    ServerType
	ImagePatterns []string
	Description   string
}

// containerDetector handles intelligent container type detection
type containerDetector struct {
	rules []ServerDetectionRule
}

// newContainerDetector creates a new container detector with predefined rules
func newContainerDetector() *containerDetector {
	rules := []ServerDetectionRule{
		// More specific patterns first to avoid conflicts
		{
			ServerType:    ServerTypeMessageQueue,
			ImagePatterns: []string{"rabbitmq:", "kafka:", "apache-kafka", "nats:", "activemq:", "pulsar:", "nsq:", "zeromq:"},
			Description:   "Message queue systems (RabbitMQ, Kafka, NATS, ActiveMQ, etc.)",
		},
		{
			ServerType:    ServerTypeDatabase,
			ImagePatterns: []string{"mysql:", "postgres:", "postgresql:", "mongo:", "mongodb:", "redis:", "mariadb:", "cassandra:", "elasticsearch:", "sqlite"},
			Description:   "Database servers (MySQL, PostgreSQL, MongoDB, Redis, etc.)",
		},
		{
			ServerType:    ServerTypeJVM,
			ImagePatterns: []string{"java:", "openjdk:", "spring-boot", "maven:", "gradle:", "jdk", "jre"},
			Description:   "JVM-based applications (Spring Boot, Java, etc.)",
		},
		{
			ServerType:    ServerTypeGo,
			ImagePatterns: []string{"golang:", "go:", "gin-", "echo-", "fiber-", "chi-", "gorilla-", "go-"},
			Description:   "Go applications (Gin, Echo, Fiber, Chi, Gorilla/Mux)",
		},
		{
			ServerType:    ServerTypeNodeJS,
			ImagePatterns: []string{"node:", "nodejs:", "npm:", "node-", "/node", "node_"},
			Description:   "Node.js applications",
		},
		{
			ServerType:    ServerTypePython,
			ImagePatterns: []string{"python:", "django", "flask", "fastapi", "gunicorn", "uwsgi"},
			Description:   "Python web applications (Django, Flask, FastAPI, etc.)",
		},
		{
			ServerType:    ServerTypePHP,
			ImagePatterns: []string{"php:", "apache-php", "nginx-php", "fpm", "laravel", "symfony", "wordpress"},
			Description:   "PHP web applications (Laravel, Symfony, WordPress, etc.)",
		},
		{
			ServerType:    ServerTypeTomcat,
			ImagePatterns: []string{"tomcat", "jetty"},
			Description:   "Java application servers",
		},
		{
			ServerType:    ServerTypeNginx,
			ImagePatterns: []string{"nginx"},
			Description:   "Nginx web server",
		},
		{
			ServerType:    ServerTypeApache,
			ImagePatterns: []string{"apache", "httpd"},
			Description:   "Apache HTTP Server",
		},
		// Future server types will be added here
	}

	return &containerDetector{rules: rules}
}

// detectServerType analyzes container image and returns detected server type
// Uses longest match first algorithm (Maximal Munch) to resolve pattern conflicts
func (cd *containerDetector) detectServerType(image string) ServerType {
	imageLower := strings.ToLower(image)

	// Track best match with length-based priority (Longest Match First)
	bestMatch := ServerTypeUnknown
	bestMatchLength := 0

	for _, rule := range cd.rules {
		for _, pattern := range rule.ImagePatterns {
			if strings.Contains(imageLower, pattern) {
				// Apply longest match first rule - prefer longer patterns
				if len(pattern) > bestMatchLength {
					bestMatch = rule.ServerType
					bestMatchLength = len(pattern)
				}
			}
		}
	}

	return bestMatch
}

// isWebServer checks if the detected server type is a web server
func (cd *containerDetector) isWebServer(serverType ServerType) bool {
	switch serverType {
	case ServerTypeNginx, ServerTypeApache, ServerTypeTomcat, ServerTypeNodeJS, ServerTypeJVM, ServerTypePython, ServerTypePHP:
		return true
	default:
		return false
	}
}

// generateGracefulShutdownCommands returns server-specific graceful shutdown commands
func (cd *containerDetector) generateGracefulShutdownCommands(serverType ServerType) []string {
	switch serverType {
	case ServerTypeNginx:
		return []string{
			"# Try nginx graceful shutdown",
			"if command -v nginx >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping nginx...\"",
			"	nginx -s quit 2>/dev/null || true",
			"fi",
		}
	case ServerTypeApache:
		return []string{
			"# Try apache graceful shutdown",
			"if command -v apache2ctl >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping apache...\"",
			"	apache2ctl graceful-stop 2>/dev/null || true",
			"fi",
		}
	case ServerTypeNodeJS:
		return []string{
			"# Try Node.js graceful shutdown",
			"if command -v node >/dev/null 2>&1 || pgrep -f \"node\" >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping Node.js applications...\"",
			"	# Send SIGTERM to all node processes",
			"	pkill -TERM node 2>/dev/null || true",
			"	# Also try pm2 if available",
			"	if command -v pm2 >/dev/null 2>&1; then",
			"		pm2 stop all 2>/dev/null || true",
			"	fi",
			"fi",
		}
	case ServerTypeTomcat:
		return []string{
			"# Try Tomcat/Jetty graceful shutdown",
			"if command -v catalina.sh >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping Tomcat...\"",
			"	catalina.sh stop 2>/dev/null || true",
			"fi",
		}
	case ServerTypeJVM:
		return []string{
			"# Try JVM application graceful shutdown",
			"if command -v java >/dev/null 2>&1 || pgrep -f \"java\" >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping JVM applications...\"",
			"	# Try Spring Boot actuator shutdown",
			"	curl -X POST http://localhost:8080/actuator/shutdown 2>/dev/null || true",
			"	curl -X POST http://localhost:8081/actuator/shutdown 2>/dev/null || true",
			"	# Send SIGTERM to all java processes",
			"	pkill -TERM java 2>/dev/null || true",
			"fi",
		}
	case ServerTypePython:
		return []string{
			"# Try Python application graceful shutdown",
			"if command -v python >/dev/null 2>&1 || pgrep -f \"python\" >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping Python applications...\"",
			"	# Send SIGTERM to gunicorn master process",
			"	pkill -TERM gunicorn 2>/dev/null || true",
			"	# Send SIGTERM to uwsgi processes",
			"	pkill -TERM uwsgi 2>/dev/null || true",
			"	# Send SIGTERM to all python processes",
			"	pkill -TERM python 2>/dev/null || true",
			"fi",
		}
	case ServerTypePHP:
		return []string{
			"# Try PHP application graceful shutdown",
			"if command -v php-fpm >/dev/null 2>&1 || pgrep -f \"php\" >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping PHP applications...\"",
			"	# Send SIGTERM to php-fpm master process",
			"	pkill -TERM php-fpm 2>/dev/null || true",
			"	# Send SIGTERM to all php processes",
			"	pkill -TERM php 2>/dev/null || true",
			"fi",
		}
	case ServerTypeGo:
		return []string{
			"# Try Go application graceful shutdown",
			"if pgrep -f \"go\" >/dev/null 2>&1 || pgrep -f \"main\" >/dev/null 2>&1; then",
			"	echo \"Gracefully stopping Go applications...\"",
			"	# Try HTTP shutdown endpoint (common in Go web servers)",
			"	curl -X POST http://localhost:8080/shutdown 2>/dev/null || true",
			"	curl -X POST http://localhost:3000/shutdown 2>/dev/null || true",
			"	# Send SIGTERM to Go processes for graceful shutdown",
			"	pkill -TERM go 2>/dev/null || true",
			"	pkill -TERM main 2>/dev/null || true",
			"fi",
		}
	case ServerTypeDatabase:
		return []string{
			"# Try Database graceful shutdown",
			"echo \"Gracefully stopping database services...\"",
			"# MySQL/MariaDB",
			"if command -v mysqladmin >/dev/null 2>&1; then",
			"	mysqladmin -u root shutdown 2>/dev/null || true",
			"fi",
			"# PostgreSQL",
			"if command -v pg_ctl >/dev/null 2>&1; then",
			"	pg_ctl stop -m smart 2>/dev/null || true",
			"fi",
			"# MongoDB",
			"if command -v mongod >/dev/null 2>&1; then",
			"	mongod --shutdown 2>/dev/null || true",
			"fi",
			"# Redis",
			"if command -v redis-cli >/dev/null 2>&1; then",
			"	redis-cli shutdown 2>/dev/null || true",
			"fi",
			"# Send SIGTERM to common database processes",
			"pkill -TERM mysqld 2>/dev/null || true",
			"pkill -TERM postgres 2>/dev/null || true",
			"pkill -TERM mongod 2>/dev/null || true",
			"pkill -TERM redis-server 2>/dev/null || true",
		}
	case ServerTypeMessageQueue:
		return []string{
			"# Try Message Queue graceful shutdown",
			"echo \"Gracefully stopping message queue services...\"",
			"# RabbitMQ",
			"if command -v rabbitmqctl >/dev/null 2>&1; then",
			"	rabbitmqctl stop_app 2>/dev/null || true",
			"fi",
			"# Apache Kafka",
			"if command -v kafka-server-stop.sh >/dev/null 2>&1; then",
			"	kafka-server-stop.sh 2>/dev/null || true",
			"fi",
			"# NATS",
			"if pgrep -f \"nats-server\" >/dev/null 2>&1; then",
			"	pkill -TERM nats-server 2>/dev/null || true",
			"fi",
			"# ActiveMQ",
			"if command -v activemq >/dev/null 2>&1; then",
			"	activemq stop 2>/dev/null || true",
			"fi",
			"# Send SIGTERM to common message queue processes",
			"pkill -TERM beam.smp 2>/dev/null || true", // RabbitMQ (Erlang)
			"pkill -TERM java 2>/dev/null || true",     // Kafka, ActiveMQ
			"pkill -TERM pulsar 2>/dev/null || true",   // Apache Pulsar
		}
	default:
		return []string{}
	}
}
