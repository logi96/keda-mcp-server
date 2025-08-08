package webhook

import (
	"log"
	"os"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	corev1 "k8s.io/api/core/v1"

	"github.com/wondermove/keda-mcp-server/internal/config"
)

// WebhookTestSuite holds test suite for webhook functionality
type WebhookTestSuite struct {
	suite.Suite
	webhookServer *WebhookServer
}

func (suite *WebhookTestSuite) SetupTest() {
	// Initialize webhook server for testing
	webhookConfig := &config.WebhookConfig{
		GracefulTermination: config.GracefulConfig{
			PreStopDelaySeconds: 30,
		},
	}
	
	// **FIX**: Create mock PrometheusMetrics for testing to avoid registry conflicts
	prometheusMetrics := createMockPrometheusMetrics()
	
	// Create logger for testing
	logger := log.New(os.Stdout, "[WEBHOOK-TEST] ", log.LstdFlags|log.Lshortfile)

	suite.webhookServer = &WebhookServer{
		Config:  webhookConfig,
		Metrics: prometheusMetrics, // Essential for isWebServerContainer method
		Logger:  logger,            // Essential for logging operations
	}
}

// TestWebhookSuite runs the test suite
func TestWebhookSuite(t *testing.T) {
	suite.Run(t, new(WebhookTestSuite))
}

// TestIsWebServerContainer_ExistingServers tests current supported servers
func (suite *WebhookTestSuite) TestIsWebServerContainer_ExistingServers() {
	testCases := []struct {
		name     string
		image    string
		expected bool
	}{
		{"nginx server", "nginx:latest", true},
		{"apache server", "apache:2.4", true},
		{"httpd server", "httpd:alpine", true},
		{"tomcat server", "tomcat:9", true},
		{"jetty server", "jetty:11", true},
		{"random image", "ubuntu:20.04", false},
		{"redis image", "redis:6", false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			container := &corev1.Container{Image: tc.image}
			result := suite.webhookServer.isWebServerContainer(container)
			assert.Equal(suite.T(), tc.expected, result)
		})
	}
}

// TestIsWebServerContainer_NodeJS tests Node.js detection (should FAIL initially)
func (suite *WebhookTestSuite) TestIsWebServerContainer_NodeJS() {
	testCases := []struct {
		name     string
		image    string
		expected bool
	}{
		{"node official", "node:18", true},
		{"node alpine", "node:18-alpine", true},
		{"nodejs image", "nodejs:latest", true},
		{"npm based", "npm:8", true},
		{"custom node app", "myapp/node-api:v1.0", true},
		{"not node", "redis:6", false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			container := &corev1.Container{Image: tc.image}
			result := suite.webhookServer.isWebServerContainer(container)
			// This should fail initially since Node.js detection is not implemented yet
			assert.Equal(suite.T(), tc.expected, result,
				"Node.js detection should work for image: %s", tc.image)
		})
	}
}

// TestCreatePreStopHook_NodeJS tests Node.js graceful shutdown in preStop hook
func (suite *WebhookTestSuite) TestCreatePreStopHook_NodeJS() {
	hook := suite.webhookServer.createPreStopHook()

	assert.NotNil(suite.T(), hook)
	assert.NotNil(suite.T(), hook.Exec)
	assert.Len(suite.T(), hook.Exec.Command, 3)
	assert.Equal(suite.T(), "/bin/sh", hook.Exec.Command[0])
	assert.Equal(suite.T(), "-c", hook.Exec.Command[1])

	script := hook.Exec.Command[2]

	// Check if Node.js graceful shutdown is included
	assert.Contains(suite.T(), script, "node",
		"PreStop hook should include Node.js graceful shutdown commands")
	assert.Contains(suite.T(), script, "SIGTERM",
		"Node.js shutdown should use SIGTERM signal")
}

// TestIsWebServerContainer_JVM tests JVM application detection (should FAIL initially)
func (suite *WebhookTestSuite) TestIsWebServerContainer_JVM() {
	testCases := []struct {
		name     string
		image    string
		expected bool
	}{
		{"spring boot official", "openjdk:11-spring-boot", true},
		{"java application", "java:17", true},
		{"openjdk image", "openjdk:11-jre", true},
		{"spring boot custom", "myapp/spring-boot:v2.0", true},
		{"maven build", "maven:3-openjdk-11", true},
		{"gradle build", "gradle:7-jdk11", true},
		{"not jvm", "ubuntu:20.04", false},
		{"not jvm redis", "redis:6", false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			container := &corev1.Container{Image: tc.image}
			result := suite.webhookServer.isWebServerContainer(container)
			// This should fail initially since JVM detection is not implemented yet
			assert.Equal(suite.T(), tc.expected, result,
				"JVM detection should work for image: %s", tc.image)
		})
	}
}

// TestCreatePreStopHook_JVM tests JVM graceful shutdown in preStop hook
func (suite *WebhookTestSuite) TestCreatePreStopHook_JVM() {
	hook := suite.webhookServer.createPreStopHook()

	assert.NotNil(suite.T(), hook)
	assert.NotNil(suite.T(), hook.Exec)
	assert.Len(suite.T(), hook.Exec.Command, 3)
	assert.Equal(suite.T(), "/bin/sh", hook.Exec.Command[0])
	assert.Equal(suite.T(), "-c", hook.Exec.Command[1])

	script := hook.Exec.Command[2]

	// Check if JVM graceful shutdown is included
	assert.Contains(suite.T(), script, "java",
		"PreStop hook should include JVM graceful shutdown commands")
	assert.Contains(suite.T(), script, "actuator",
		"JVM shutdown should include Spring Boot actuator support")
}

// TestIsWebServerContainer_Python tests Python application detection (should FAIL initially)
func (suite *WebhookTestSuite) TestIsWebServerContainer_Python() {
	testCases := []struct {
		name     string
		image    string
		expected bool
	}{
		{"python official", "python:3.9", true},
		{"python slim", "python:3.11-slim", true},
		{"django app", "myapp/django:v1.0", true},
		{"flask app", "flask:latest", true},
		{"fastapi app", "tiangolo/fastapi:latest", true},
		{"gunicorn", "gunicorn:latest", true},
		{"not python", "redis:6", false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			container := &corev1.Container{Image: tc.image}
			result := suite.webhookServer.isWebServerContainer(container)
			assert.Equal(suite.T(), tc.expected, result,
				"Python detection should work for image: %s", tc.image)
		})
	}
}

// TestCreatePreStopHook_Python tests Python graceful shutdown in preStop hook
func (suite *WebhookTestSuite) TestCreatePreStopHook_Python() {
	hook := suite.webhookServer.createPreStopHook()

	assert.NotNil(suite.T(), hook)
	script := hook.Exec.Command[2]

	// Check if Python graceful shutdown is included
	assert.Contains(suite.T(), script, "python",
		"PreStop hook should include Python graceful shutdown commands")
	assert.Contains(suite.T(), script, "gunicorn",
		"Python shutdown should include Gunicorn support")
}

// TestIsWebServerContainer_PHP tests PHP application detection
func (suite *WebhookTestSuite) TestIsWebServerContainer_PHP() {
	testCases := []struct {
		name     string
		image    string
		expected bool
	}{
		{"php official", "php:8.1", true},
		{"php fpm", "php:8.1-fpm", true},
		{"php apache", "php:8.1-apache", true},
		{"laravel app", "laravel/laravel:latest", true},
		{"symfony app", "symfony/skeleton:latest", true},
		{"wordpress", "wordpress:latest", true},
		{"not php", "redis:6", false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			container := &corev1.Container{Image: tc.image}
			result := suite.webhookServer.isWebServerContainer(container)
			assert.Equal(suite.T(), tc.expected, result,
				"PHP detection should work for image: %s", tc.image)
		})
	}
}

// TestCreatePreStopHook_PHP tests PHP graceful shutdown in preStop hook
func (suite *WebhookTestSuite) TestCreatePreStopHook_PHP() {
	hook := suite.webhookServer.createPreStopHook()

	assert.NotNil(suite.T(), hook)
	script := hook.Exec.Command[2]

	// Check if PHP graceful shutdown is included
	assert.Contains(suite.T(), script, "php",
		"PreStop hook should include PHP graceful shutdown commands")
	assert.Contains(suite.T(), script, "php-fpm",
		"PHP shutdown should include PHP-FPM support")
}

// Benchmark tests for performance validation
func BenchmarkIsWebServerContainer(b *testing.B) {
	webhookConfig := &config.WebhookConfig{
		GracefulTermination: config.GracefulConfig{
			PreStopDelaySeconds: 30,
		},
	}
	// **FIX**: Add mock PrometheusMetrics and Logger to prevent nil pointer dereference
	prometheusMetrics := createMockPrometheusMetrics()
	logger := log.New(os.Stdout, "[WEBHOOK-BENCH] ", log.LstdFlags|log.Lshortfile)
	ws := &WebhookServer{
		Config:  webhookConfig,
		Metrics: prometheusMetrics,
		Logger:  logger,
	}
	container := &corev1.Container{Image: "node:18-alpine"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ws.isWebServerContainer(container)
	}
}

// createMockPrometheusMetrics creates mock metrics for testing without registry registration
func createMockPrometheusMetrics() *PrometheusMetrics {
	// Create mock CounterVec with correct label cardinality for ServerTypeDetected
	mockServerTypeCounterVec := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "test_server_type_detected",
			Help: "Test mock counter for server type detection",
		},
		[]string{"server_type", "image_registry", "accuracy"},
	)
	
	// Create generic mock CounterVec for other metrics
	mockCounterVec := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "test_mock_counter",
			Help: "Test mock counter for webhook testing",
		},
		[]string{"test_label"},
	)

	// Create mock HistogramVec with correct labels for DetectionDuration
	mockDetectionHistogramVec := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "test_detection_duration",
			Help: "Test mock histogram for detection duration",
		},
		[]string{"server_type", "detection_method"},
	)
	
	// Create mock HistogramVec with 2 labels for ModelConfidence
	mockConfidenceHistogramVec := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "test_model_confidence",
			Help: "Test mock histogram for model confidence",
		},
		[]string{"server_type", "confidence_method"},
	)
	
	// Generic mock HistogramVec for other metrics
	mockHistogramVec := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "test_mock_histogram",
			Help: "Test mock histogram for webhook testing",
		},
		[]string{"test_label"},
	)

	mockGauge := prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "test_mock_gauge",
			Help: "Test mock gauge for webhook testing",
		},
	)

	return &PrometheusMetrics{
		// Essential fields for testing
		RequestsTotal:       mockCounterVec,
		RequestDuration:     mockHistogramVec,
		MutationsTotal:      mockCounterVec,
		ErrorsTotal:         mockCounterVec,
		DetectionAccuracy:   mockGauge,
		ServerTypeDetected:  mockServerTypeCounterVec, // Use correct 3-label mock
		DetectionDuration:   mockDetectionHistogramVec,    // Use 2-label mock
		ModelConfidence:     mockConfidenceHistogramVec,  // Use 2-label mock
		WebhookUptime:       mockGauge,
		ConcurrentRequests:  mockGauge,
		QueueDepth:          mockGauge,
		ResponseSize:        mockHistogramVec,
		TLSCertExpiry:       mockGauge,
		SecurityViolations:  mockCounterVec,
		AuthFailures:        mockCounterVec,
		CostSavingsEstimate: mockGauge,
		ResourceOptimized:   mockCounterVec,
		EfficiencyRatio:     mockGauge,
		startTime:           time.Now(),
		activeRequests:      0,
	}
}
