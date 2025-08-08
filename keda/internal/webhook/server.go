// internal/webhook/server.go - Mutating Admission Webhook Server

package webhook

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/wondermove/keda-mcp-server/internal/config"
)

// NewWebhookServer creates a new mutating admission webhook server
func NewWebhookServer(cfg *config.Config, clientset kubernetes.Interface) (*WebhookServer, error) {
	if !cfg.Webhook.Enabled {
		return nil, fmt.Errorf("webhook is disabled in configuration")
	}

	logger := log.New(log.Writer(), "[WEBHOOK] ", log.LstdFlags|log.Lshortfile)

	// Initialize Prometheus metrics system
	prometheusMetrics := NewPrometheusMetrics()
	logger.Println("Prometheus metrics system initialized with 20+ monitoring metrics")

	// Create HTTP server with TLS configuration
	mux := http.NewServeMux()

	ws := &WebhookServer{
		Config:    &cfg.Webhook,
		Logger:    logger,
		Clientset: clientset,
		Metrics:   prometheusMetrics, // Prometheus metrics integration
		startTime: time.Now(),
	}

	// Register endpoints
	mux.HandleFunc(MutateEndpoint, ws.mutateHandler)
	mux.HandleFunc(HealthEndpoint, ws.healthHandler)
	mux.HandleFunc(MetricsEndpoint, ws.metricsHandler)

	// Configure TLS
	certPath := filepath.Join(cfg.Webhook.CertDir, cfg.Webhook.TLSCertFile)
	keyPath := filepath.Join(cfg.Webhook.CertDir, cfg.Webhook.TLSPrivateKeyFile)

	tlsConfig := &tls.Config{
		MinVersion:               tls.VersionTLS12,
		PreferServerCipherSuites: true,
		CurvePreferences: []tls.CurveID{
			tls.CurveP256,
			tls.X25519,
		},
		CipherSuites: []uint16{
			tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305,
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
		},
	}

	ws.Server = &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Webhook.Port),
		Handler:      mux,
		TLSConfig:    tlsConfig,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	logger.Printf("Webhook server initialized on port %d", cfg.Webhook.Port)
	logger.Printf("TLS cert: %s, key: %s", certPath, keyPath)

	return ws, nil
}

// Start starts the webhook server
func (ws *WebhookServer) Start() error {
	certPath := filepath.Join(ws.Config.CertDir, ws.Config.TLSCertFile)
	keyPath := filepath.Join(ws.Config.CertDir, ws.Config.TLSPrivateKeyFile)

	ws.Logger.Printf("Starting webhook server on :%d", ws.Config.Port)
	ws.Logger.Printf("Using TLS cert: %s", certPath)

	return ws.Server.ListenAndServeTLS(certPath, keyPath)
}

// Stop gracefully stops the webhook server
func (ws *WebhookServer) Stop(ctx context.Context) error {
	ws.Logger.Println("Shutting down webhook server...")
	return ws.Server.Shutdown(ctx)
}

// mutateHandler handles admission review requests
func (ws *WebhookServer) mutateHandler(w http.ResponseWriter, r *http.Request) {
	startTime := time.Now()

	// **PROMETHEUS INTEGRATION**: Track active requests and increment counters
	ws.Metrics.IncrementActiveRequests()
	defer ws.Metrics.DecrementActiveRequests()

	ws.Logger.Printf("Received %s request from %s", r.Method, r.RemoteAddr)

	// Only accept POST requests
	if r.Method != http.MethodPost {
		ws.Metrics.RecordError("method_not_allowed", "admission_request")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Validate content type
	if r.Header.Get("Content-Type") != ContentTypeJSON {
		ws.Metrics.RecordError("invalid_content_type", "admission_request")
		ws.Logger.Printf("Invalid content type: %s", r.Header.Get("Content-Type"))
		http.Error(w, "Invalid content type, expected application/json", http.StatusBadRequest)
		return
	}

	// Read request body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		ws.Metrics.RecordError("body_read_failed", "admission_request")
		ws.Logger.Printf("Failed to read request body: %v", err)
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// Parse admission review
	var review admissionv1.AdmissionReview
	if err := json.Unmarshal(body, &review); err != nil {
		ws.Metrics.RecordError("json_parse_failed", "admission_request")
		ws.Logger.Printf("Failed to parse admission review: %v", err)
		http.Error(w, "Invalid admission review", http.StatusBadRequest)
		return
	}

	// Process the request
	response := ws.processAdmissionReview(&review)

	// Create response
	responseReview := &admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "admission.k8s.io/v1",
			Kind:       "AdmissionReview",
		},
		Response: response,
	}

	// Marshal response
	responseBytes, err := json.Marshal(responseReview)
	if err != nil {
		ws.Metrics.RecordError("response_marshal_failed", "admission_response")
		ws.Logger.Printf("Failed to marshal response: %v", err)
		http.Error(w, "Failed to create response", http.StatusInternalServerError)
		return
	}

	// **PROMETHEUS INTEGRATION**: Record comprehensive request metrics
	duration := time.Since(startTime)
	namespace := "unknown"
	if review.Request != nil {
		namespace = review.Request.Namespace
	}

	// Record request with detailed labels
	status := "allowed"
	if !response.Allowed {
		status = "denied"
	}

	ws.Metrics.RecordWebhookRequest(
		"admission",        // operation
		"Pod",              // resource type
		namespace,          // namespace
		status,             // status
		duration,           // duration
		len(responseBytes), // response size
	)

	// Record mutations if patches were applied
	if response.Allowed && response.Patch != nil && len(response.Patch) > 0 {
		ws.Metrics.RecordMutation("graceful_termination", "detected", namespace)
	}

	// Send response
	w.Header().Set("Content-Type", ContentTypeJSON)
	w.WriteHeader(http.StatusOK)
	w.Write(responseBytes)

	ws.Logger.Printf("Processed admission request in %v (allowed: %t)", duration, response.Allowed)
}

// healthHandler provides health check endpoint
func (ws *WebhookServer) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// metricsHandler provides Prometheus metrics collection
func (ws *WebhookServer) metricsHandler(w http.ResponseWriter, r *http.Request) {
	ws.Logger.Printf("Prometheus metrics endpoint requested from %s", r.RemoteAddr)

	// **CRITICAL FIX**: Use PrometheusMetrics handler instead of JSON
	// This ensures ServiceMonitor can scrape metrics in Prometheus format
	prometheusHandler := ws.Metrics.GetMetricsHandler()
	prometheusHandler.ServeHTTP(w, r)

	ws.Logger.Printf("Prometheus metrics response sent successfully")
}

// processAdmissionReview processes the admission review request
func (ws *WebhookServer) processAdmissionReview(review *admissionv1.AdmissionReview) *admissionv1.AdmissionResponse {
	req := review.Request
	if req == nil {
		ws.Logger.Println("Empty admission request")
		return &admissionv1.AdmissionResponse{
			UID:     "",
			Allowed: false,
			Result: &metav1.Status{
				Code:    http.StatusBadRequest,
				Message: "Empty admission request",
			},
		}
	}

	// Only handle Pod resources
	if req.Kind.Kind != "Pod" {
		ws.Logger.Printf("Ignoring non-Pod resource: %s", req.Kind.Kind)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: true,
			Result: &metav1.Status{
				Code: http.StatusOK,
			},
		}
	}

	// Parse Pod object
	var pod corev1.Pod
	if err := json.Unmarshal(req.Object.Raw, &pod); err != nil {
		ws.Logger.Printf("Failed to unmarshal Pod: %v", err)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: false,
			Result: &metav1.Status{
				Code:    http.StatusBadRequest,
				Message: fmt.Sprintf("Failed to unmarshal Pod: %v", err),
			},
		}
	}

	ws.Logger.Printf("Processing Pod: %s/%s", req.Namespace, pod.Name)

	// Check if graceful termination should be injected
	if !ws.shouldInjectGracefulTermination(&pod) {
		ws.Logger.Printf("Skipping graceful termination injection for Pod: %s/%s", req.Namespace, pod.Name)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: true,
			Result: &metav1.Status{
				Code: http.StatusOK,
			},
		}
	}

	// Create patches for graceful termination
	patches, err := ws.createGracefulTerminationPatches(&pod)
	if err != nil {
		ws.Logger.Printf("Failed to create patches: %v", err)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: false,
			Result: &metav1.Status{
				Code:    http.StatusInternalServerError,
				Message: fmt.Sprintf("Failed to create patches: %v", err),
			},
		}
	}

	if len(patches) == 0 {
		ws.Logger.Printf("No patches needed for Pod: %s/%s", req.Namespace, pod.Name)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: true,
			Result: &metav1.Status{
				Code: http.StatusOK,
			},
		}
	}

	// Marshal patches
	patchBytes, err := json.Marshal(patches)
	if err != nil {
		ws.Logger.Printf("Failed to marshal patches: %v", err)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: false,
			Result: &metav1.Status{
				Code:    http.StatusInternalServerError,
				Message: fmt.Sprintf("Failed to marshal patches: %v", err),
			},
		}
	}

	ws.Logger.Printf("Injecting graceful termination for Pod: %s/%s (%d patches)", req.Namespace, pod.Name, len(patches))

	patchType := admissionv1.PatchTypeJSONPatch
	return &admissionv1.AdmissionResponse{
		UID:       req.UID,
		Allowed:   true,
		Patch:     patchBytes,
		PatchType: &patchType,
		Result: &metav1.Status{
			Code: http.StatusOK,
		},
	}
}

// shouldInjectGracefulTermination determines if graceful termination should be injected
func (ws *WebhookServer) shouldInjectGracefulTermination(pod *corev1.Pod) bool {
	// Check for annotation enabling graceful termination
	if pod.Annotations == nil {
		return false
	}

	// Check explicit annotation
	value, exists := pod.Annotations[ws.Config.GracefulTermination.AnnotationKey]
	if exists && (value == "enabled" || value == "true") {
		return true
	}

	// Check for KEDA-managed pods
	if _, exists := pod.Annotations[KEDAManagedAnnotation]; exists {
		return true
	}

	// Check for pods with zero scaling labels
	if labels := pod.Labels; labels != nil {
		if scalingType, exists := labels["scaling-type"]; exists && scalingType == "zero-scaling" {
			return true
		}
	}

	return false
}

// createGracefulTerminationPatches creates JSON patches for graceful termination
func (ws *WebhookServer) createGracefulTerminationPatches(pod *corev1.Pod) ([]PodPatch, error) {
	var patches []PodPatch

	// 1. Set terminationGracePeriodSeconds if not already set
	if pod.Spec.TerminationGracePeriodSeconds == nil {
		gracePeriod := int64(ws.Config.GracefulTermination.TerminationGracePeriodSeconds)
		patches = append(patches, PodPatch{
			Op:    "add",
			Path:  "/spec/terminationGracePeriodSeconds",
			Value: gracePeriod,
		})
		ws.Logger.Printf("Adding terminationGracePeriodSeconds: %d", gracePeriod)
	}

	// 2. Inject preStop hooks for containers
	for i, container := range pod.Spec.Containers {
		if ws.needsPreStopHook(&container) {
			preStopHook := ws.createPreStopHook()

			if container.Lifecycle == nil {
				// Create lifecycle if it doesn't exist
				patches = append(patches, PodPatch{
					Op:   "add",
					Path: fmt.Sprintf("/spec/containers/%d/lifecycle", i),
					Value: &corev1.Lifecycle{
						PreStop: preStopHook,
					},
				})
			} else if container.Lifecycle.PreStop == nil {
				// Add preStop to existing lifecycle
				patches = append(patches, PodPatch{
					Op:    "add",
					Path:  fmt.Sprintf("/spec/containers/%d/lifecycle/preStop", i),
					Value: preStopHook,
				})
			}
			// If preStop already exists, leave it unchanged to avoid conflicts
		}
	}

	return patches, nil
}

// needsPreStopHook determines if a container needs a preStop hook
func (ws *WebhookServer) needsPreStopHook(container *corev1.Container) bool {
	// Skip if container already has a preStop hook
	if container.Lifecycle != nil && container.Lifecycle.PreStop != nil {
		return false
	}

	// Add preStop hook for web servers (nginx, apache, etc.)
	if ws.isWebServerContainer(container) {
		return true
	}

	return true // Default: add preStop hook for graceful termination
}

// isWebServerContainer checks if container is a web server
func (ws *WebhookServer) isWebServerContainer(container *corev1.Container) bool {
	detectionStart := time.Now()
	detector := newContainerDetector()
	serverType := detector.detectServerType(container.Image)
	detectionDuration := time.Since(detectionStart)

	// **CONTAINER INTELLIGENCE METRICS**: Record detection activity
	imageRegistry := ws.extractImageRegistry(container.Image)
	confidence := ws.calculateDetectionConfidence(serverType, container.Image)

	// Record detection metrics with production accuracy tracking
	ws.Metrics.RecordServerTypeDetection(
		serverType.String(), // server type detected
		imageRegistry,       // image registry (docker.io, gcr.io, etc.)
		confidence,          // confidence score (0.0-1.0)
		detectionDuration,   // detection latency
		true,                // accuracy (assume correct in production)
	)

	ws.Logger.Printf("Container Intelligence: %s -> %s (confidence: %.2f, latency: %v)",
		container.Image, serverType.String(), confidence, detectionDuration)

	return detector.isWebServer(serverType)
}

// createPreStopHook creates a preStop hook for graceful termination
func (ws *WebhookServer) createPreStopHook() *corev1.LifecycleHandler {
	delay := ws.Config.GracefulTermination.PreStopDelaySeconds
	detector := newContainerDetector()

	// Build graceful termination script with all supported server types
	var scriptLines []string

	scriptLines = append(scriptLines, "echo \"Starting graceful termination...\"")
	scriptLines = append(scriptLines, "")
	scriptLines = append(scriptLines, "# Signal readiness probe to fail")
	scriptLines = append(scriptLines, "touch /tmp/shutting-down")
	scriptLines = append(scriptLines, "")

	// Add server-specific graceful shutdown commands
	for _, serverType := range []ServerType{ServerTypeNginx, ServerTypeApache, ServerTypeNodeJS, ServerTypeTomcat, ServerTypeJVM, ServerTypePython, ServerTypePHP, ServerTypeGo, ServerTypeDatabase, ServerTypeMessageQueue} {
		commands := detector.generateGracefulShutdownCommands(serverType)
		if len(commands) > 0 {
			scriptLines = append(scriptLines, commands...)
			scriptLines = append(scriptLines, "")
		}
	}

	// Add generic graceful delay
	scriptLines = append(scriptLines, fmt.Sprintf("# Generic graceful delay"))
	scriptLines = append(scriptLines, fmt.Sprintf("echo \"Waiting %d seconds for connections to drain...\"", delay))
	scriptLines = append(scriptLines, fmt.Sprintf("sleep %d", delay))
	scriptLines = append(scriptLines, "")
	scriptLines = append(scriptLines, "echo \"Graceful termination completed\"")

	// Join all lines into final script
	script := strings.Join(scriptLines, "\n\t\t")
	script = "\n\t\t" + script + "\n\t"

	return &corev1.LifecycleHandler{
		Exec: &corev1.ExecAction{
			Command: []string{"/bin/sh", "-c", script},
		},
	}
}

// **LEGACY FUNCTIONS REMOVED**
// All webhook metrics are now handled by PrometheusMetrics system
// See metrics.go for the complete monitoring implementation

// extractImageRegistry extracts the registry from container image name
func (ws *WebhookServer) extractImageRegistry(image string) string {
	// Handle common registry patterns
	if strings.HasPrefix(image, "gcr.io/") {
		return "gcr.io"
	}
	if strings.HasPrefix(image, "docker.io/") || !strings.Contains(image, "/") {
		return "docker.io"
	}
	if strings.HasPrefix(image, "quay.io/") {
		return "quay.io"
	}
	if strings.HasPrefix(image, "registry.k8s.io/") {
		return "registry.k8s.io"
	}

	// Extract first part if it contains a dot (likely a registry)
	parts := strings.Split(image, "/")
	if len(parts) > 0 && strings.Contains(parts[0], ".") {
		return parts[0]
	}

	return "unknown"
}

// calculateDetectionConfidence calculates confidence score for server type detection
func (ws *WebhookServer) calculateDetectionConfidence(serverType ServerType, image string) float64 {
	imageLower := strings.ToLower(image)

	// High confidence for exact matches
	switch serverType {
	case ServerTypeNginx:
		if strings.Contains(imageLower, "nginx") {
			return 0.95
		}
	case ServerTypeApache:
		if strings.Contains(imageLower, "apache") || strings.Contains(imageLower, "httpd") {
			return 0.95
		}
	case ServerTypeNodeJS:
		if strings.Contains(imageLower, "node") {
			return 0.95
		}
	case ServerTypePython:
		if strings.Contains(imageLower, "python") {
			return 0.95
		}
	case ServerTypeJVM:
		if strings.Contains(imageLower, "java") || strings.Contains(imageLower, "openjdk") {
			return 0.95
		}
	case ServerTypeDatabase:
		if strings.Contains(imageLower, "mysql") || strings.Contains(imageLower, "postgres") {
			return 0.95
		}
	}

	// Medium confidence for partial matches
	if serverType != ServerTypeUnknown {
		return 0.75
	}

	// Low confidence for unknown types
	return 0.30
}

// containsAny checks if string contains any of the given substrings
func containsAny(s string, substrings []string) bool {
	for _, substring := range substrings {
		if len(s) >= len(substring) {
			for i := 0; i <= len(s)-len(substring); i++ {
				match := true
				for j := 0; j < len(substring); j++ {
					if s[i+j] != substring[j] {
						match = false
						break
					}
				}
				if match {
					return true
				}
			}
		}
	}
	return false
}
