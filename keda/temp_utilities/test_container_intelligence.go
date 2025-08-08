package main

import (
	"fmt"
	"github.com/wondermove/keda-mcp-server/internal/webhook"
)

func main() {
	fmt.Println("=== Container Intelligence Detection Test ===")

	// 테스트 이미지들 - 10가지 서버 타입별로 대표 이미지
	testImages := []struct {
		image        string
		expectedType string
		description  string
	}{
		// Web Servers
		{"nginx:latest", "nginx", "Nginx Web Server"},
		{"apache:2.4", "apache", "Apache HTTP Server"},
		{"httpd:latest", "apache", "Apache HTTP Server (httpd)"},

		// Application Servers
		{"tomcat:9.0", "tomcat", "Apache Tomcat"},
		{"jetty:11-jre11", "tomcat", "Eclipse Jetty"},
		{"node:18-alpine", "nodejs", "Node.js Runtime"},

		// Runtime Environments
		{"python:3.11", "python", "Python Runtime"},
		{"python:3.9-django", "python", "Django Application"},
		{"php:8.1-fpm", "php", "PHP with FPM"},
		{"golang:1.19", "go", "Go Runtime"},
		{"openjdk:17", "jvm", "OpenJDK JVM"},

		// Databases
		{"mysql:8.0", "database", "MySQL Database"},
		{"postgres:14", "database", "PostgreSQL Database"},
		{"mongo:6.0", "database", "MongoDB"},
		{"redis:7-alpine", "database", "Redis"},

		// Message Queues
		{"rabbitmq:3.11", "messagequeue", "RabbitMQ"},
		{"confluentinc/cp-kafka:latest", "messagequeue", "Apache Kafka"},
		{"nats:2.9", "messagequeue", "NATS Server"},

		// Unknown/Custom
		{"myapp:latest", "unknown", "Custom Application"},
		{"busybox:latest", "unknown", "BusyBox Utility"},
	}

	// Container detector 생성 (internal 패키지 접근을 위해 임시로 public 함수가 필요함)
	detector := webhook.NewContainerDetector() // 이 함수가 없다면 생성해야 함

	successCount := 0
	totalCount := len(testImages)

	fmt.Printf("\nTesting %d container images...\n\n", totalCount)

	for i, test := range testImages {
		fmt.Printf("[%d/%d] Testing: %s\n", i+1, totalCount, test.image)

		// 서버 타입 감지
		serverType := detector.DetectServerType(test.image)
		detected := serverType.String()

		// 결과 확인
		if detected == test.expectedType {
			fmt.Printf("  ✅ SUCCESS: Detected '%s' (expected '%s')\n", detected, test.expectedType)
			fmt.Printf("  📝 Description: %s\n", test.description)
			successCount++
		} else {
			fmt.Printf("  ❌ FAILED: Detected '%s', expected '%s'\n", detected, test.expectedType)
			fmt.Printf("  📝 Description: %s\n", test.description)
		}

		// Graceful shutdown 명령어도 테스트
		commands := detector.GenerateGracefulShutdownCommands(serverType)
		if len(commands) > 0 {
			fmt.Printf("  🔧 Graceful shutdown: %d commands available\n", len(commands))
		} else {
			fmt.Printf("  ⚠️  No graceful shutdown commands\n")
		}

		fmt.Println()
	}

	// 결과 요약
	fmt.Printf("=== Test Results ===\n")
	fmt.Printf("Success Rate: %d/%d (%.1f%%)\n", successCount, totalCount, float64(successCount)/float64(totalCount)*100)

	if successCount == totalCount {
		fmt.Printf("🎉 ALL TESTS PASSED! Container Intelligence is working perfectly.\n")
	} else {
		fmt.Printf("⚠️  Some tests failed. Need investigation.\n")
	}
}
