package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Simple webhook server for Container Intelligence
type WebhookServer struct {
	server           *http.Server
	requestsTotal    int64
	requestsAllowed  int64
	requestsDenied   int64
	mutationsTotal   int64
	errorsTotal      int64
	startTime        time.Time
}

// PodPatch represents a JSON patch operation
type PodPatch struct {
	Op    string      `json:"op"`
	Path  string      `json:"path"`
	Value interface{} `json:"value,omitempty"`
}

func main() {
	log.Println("🚀 Starting Container Intelligence Webhook Server...")
	
	// Get configuration from environment
	port := getEnvOrDefault("WEBHOOK_PORT", "9443")
	certDir := getEnvOrDefault("WEBHOOK_CERT_DIR", "/tmp/webhook-certs")
	certFile := fmt.Sprintf("%s/tls.crt", certDir)
	keyFile := fmt.Sprintf("%s/tls.key", certDir)
	
	log.Printf("📋 Configuration:")
	log.Printf("   Port: %s", port)
	log.Printf("   Cert Dir: %s", certDir)
	log.Printf("   Cert File: %s", certFile)
	log.Printf("   Key File: %s", keyFile)
	
	// Create webhook server
	webhook := &WebhookServer{
		startTime: time.Now(),
	}
	
	// Setup routes
	mux := http.NewServeMux()
	mux.HandleFunc("/mutate", webhook.mutateHandler)
	mux.HandleFunc("/healthz", webhook.healthHandler)
	mux.HandleFunc("/metrics", webhook.metricsHandler)
	
	// Configure TLS server
	webhook.server = &http.Server{
		Addr:         ":" + port,
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	
	log.Printf("🔧 Starting HTTPS server on port %s...", port)
	
	// Start server with TLS
	if err := webhook.server.ListenAndServeTLS(certFile, keyFile); err != nil && err != http.ErrServerClosed {
		log.Fatalf("❌ Server failed to start: %v", err)
	}
	
	log.Println("🛑 Server shutdown complete")
}

// mutateHandler handles admission review requests
func (ws *WebhookServer) mutateHandler(w http.ResponseWriter, r *http.Request) {
	startTime := time.Now()
	atomic.AddInt64(&ws.requestsTotal, 1)
	
	log.Printf("📨 Received %s request from %s", r.Method, r.RemoteAddr)
	
	// Only accept POST requests
	if r.Method != http.MethodPost {
		atomic.AddInt64(&ws.errorsTotal, 1)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	
	// Validate content type
	if r.Header.Get("Content-Type") != "application/json" {
		atomic.AddInt64(&ws.errorsTotal, 1)
		log.Printf("❌ Invalid content type: %s", r.Header.Get("Content-Type"))
		http.Error(w, "Invalid content type, expected application/json", http.StatusBadRequest)
		return
	}
	
	// Read request body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		atomic.AddInt64(&ws.errorsTotal, 1)
		log.Printf("❌ Failed to read request body: %v", err)
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	
	// Parse admission review
	var review admissionv1.AdmissionReview
	if err := json.Unmarshal(body, &review); err != nil {
		atomic.AddInt64(&ws.errorsTotal, 1)
		log.Printf("❌ Failed to parse admission review: %v", err)
		http.Error(w, "Invalid admission review", http.StatusBadRequest)
		return
	}
	
	// Process the request
	response := ws.processAdmissionReview(&review)
	
	// Track metrics
	if response.Allowed {
		atomic.AddInt64(&ws.requestsAllowed, 1)
		if response.Patch != nil && len(response.Patch) > 0 {
			atomic.AddInt64(&ws.mutationsTotal, 1)
		}
	} else {
		atomic.AddInt64(&ws.requestsDenied, 1)
	}
	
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
		atomic.AddInt64(&ws.errorsTotal, 1)
		log.Printf("❌ Failed to marshal response: %v", err)
		http.Error(w, "Failed to create response", http.StatusInternalServerError)
		return
	}
	
	// Send response
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(responseBytes)
	
	duration := time.Since(startTime)
	log.Printf("✅ Processed admission request in %v (allowed: %t)", duration, response.Allowed)
}

// processAdmissionReview processes the admission review request
func (ws *WebhookServer) processAdmissionReview(review *admissionv1.AdmissionReview) *admissionv1.AdmissionResponse {
	req := review.Request
	if req == nil {
		log.Println("❌ Empty admission request")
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
		log.Printf("⏭️ Ignoring non-Pod resource: %s", req.Kind.Kind)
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
		log.Printf("❌ Failed to unmarshal Pod: %v", err)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: false,
			Result: &metav1.Status{
				Code:    http.StatusBadRequest,
				Message: fmt.Sprintf("Failed to unmarshal Pod: %v", err),
			},
		}
	}
	
	log.Printf("🔍 Processing Pod: %s/%s", req.Namespace, pod.Name)
	
	// Check if graceful termination should be injected
	if !ws.shouldInjectGracefulTermination(&pod) {
		log.Printf("⏭️ Skipping graceful termination injection for Pod: %s/%s", req.Namespace, pod.Name)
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
		log.Printf("❌ Failed to create patches: %v", err)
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
		log.Printf("➡️ No patches needed for Pod: %s/%s", req.Namespace, pod.Name)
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
		log.Printf("❌ Failed to marshal patches: %v", err)
		return &admissionv1.AdmissionResponse{
			UID:     req.UID,
			Allowed: false,
			Result: &metav1.Status{
				Code:    http.StatusInternalServerError,
				Message: fmt.Sprintf("Failed to marshal patches: %v", err),
			},
		}
	}
	
	log.Printf("🎯 Injecting graceful termination for Pod: %s/%s (%d patches)", req.Namespace, pod.Name, len(patches))
	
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
	value, exists := pod.Annotations["skuber-plus.io/graceful-termination"]
	if exists && (value == "enabled" || value == "true") {
		return true
	}
	
	// Check for KEDA-managed pods
	if _, exists := pod.Annotations["keda.sh/http-scaling-enabled"]; exists {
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
		gracePeriod := int64(60) // 60 seconds
		patches = append(patches, PodPatch{
			Op:    "add",
			Path:  "/spec/terminationGracePeriodSeconds",
			Value: gracePeriod,
		})
		log.Printf("📋 Adding terminationGracePeriodSeconds: %d", gracePeriod)
	}
	
	// 2. Inject preStop hooks for containers
	for i, container := range pod.Spec.Containers {
		if ws.needsPreStopHook(&container) {
			preStopHook := ws.createPreStopHook(&container)
			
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
	
	// Add preStop hook for common server types
	image := strings.ToLower(container.Image)
	serverTypes := []string{"nginx", "apache", "httpd", "node", "python", "php", "golang", "go", "mysql", "postgres", "redis"}
	
	for _, serverType := range serverTypes {
		if strings.Contains(image, serverType) {
			return true
		}
	}
	
	return true // Default: add preStop hook for graceful termination
}

// createPreStopHook creates a preStop hook for graceful termination
func (ws *WebhookServer) createPreStopHook(container *corev1.Container) *corev1.LifecycleHandler {
	// Simple graceful termination script
	script := `
echo "🛑 Starting graceful termination..."
# Signal readiness probe to fail
touch /tmp/shutting-down
# Wait for connections to drain
echo "⏰ Waiting 15 seconds for connections to drain..."
sleep 15
echo "✅ Graceful termination completed"
`
	
	return &corev1.LifecycleHandler{
		Exec: &corev1.ExecAction{
			Command: []string{"/bin/sh", "-c", strings.TrimSpace(script)},
		},
	}
}

// healthHandler provides health check endpoint
func (ws *WebhookServer) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// metricsHandler provides basic metrics
func (ws *WebhookServer) metricsHandler(w http.ResponseWriter, r *http.Request) {
	uptime := time.Since(ws.startTime)
	requestsTotal := atomic.LoadInt64(&ws.requestsTotal)
	requestsAllowed := atomic.LoadInt64(&ws.requestsAllowed)
	requestsDenied := atomic.LoadInt64(&ws.requestsDenied)
	mutationsTotal := atomic.LoadInt64(&ws.mutationsTotal)
	errorsTotal := atomic.LoadInt64(&ws.errorsTotal)
	
	metrics := map[string]interface{}{
		"webhook_info": map[string]interface{}{
			"status":         "running",
			"version":        "v1.0.0",
			"uptime_seconds": uptime.Seconds(),
			"start_time":     ws.startTime.Format(time.RFC3339),
		},
		"request_metrics": map[string]interface{}{
			"requests_total":   requestsTotal,
			"requests_allowed": requestsAllowed,
			"requests_denied":  requestsDenied,
			"errors_total":     errorsTotal,
		},
		"mutation_metrics": map[string]interface{}{
			"mutations_total": mutationsTotal,
		},
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(metrics)
}

// getEnvOrDefault gets environment variable or returns default value
func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}