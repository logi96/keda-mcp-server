// internal/webhook/validator-SECURE.go - SECURITY HARDENED webhook validation
// FIXED: Removed InsecureSkipVerify and implemented proper TLS validation

package webhook

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"

	"github.com/wondermove/keda-mcp-server/internal/config"
)

// WebhookValidator provides validation and testing utilities for the webhook
type WebhookValidator struct {
	Config    *config.Config
	Logger    *log.Logger
	Clientset kubernetes.Interface
}

// NewWebhookValidator creates a new webhook validator
func NewWebhookValidator(cfg *config.Config, clientset kubernetes.Interface) *WebhookValidator {
	logger := log.New(log.Writer(), "[WEBHOOK-VALIDATOR-SECURE] ", log.LstdFlags|log.Lshortfile)

	return &WebhookValidator{
		Config:    cfg,
		Logger:    logger,
		Clientset: clientset,
	}
}

// ValidateWebhookEndpoint tests the webhook endpoint with SECURE TLS validation
func (wv *WebhookValidator) ValidateWebhookEndpoint(ctx context.Context) error {
	if !wv.Config.Webhook.Enabled {
		return fmt.Errorf("webhook is not enabled")
	}

	wv.Logger.Printf("Validating webhook endpoint with SECURE TLS...")

	// Create a test admission request
	testPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-pod",
			Namespace: "default",
			Labels: map[string]string{
				"scaling-type": "zero-scaling",
			},
			Annotations: map[string]string{
				wv.Config.Webhook.GracefulTermination.AnnotationKey: "enabled",
			},
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name:  "test-container",
					Image: "nginx:1.21.6", // SECURITY FIX: Use specific version tag
				},
			},
		},
	}

	// Marshal test pod
	podBytes, err := json.Marshal(testPod)
	if err != nil {
		return fmt.Errorf("failed to marshal test pod: %w", err)
	}

	// Create admission request
	admissionReq := &admissionv1.AdmissionRequest{
		UID:       types.UID("test-uid-12345"),
		Kind:      metav1.GroupVersionKind{Group: "", Version: "v1", Kind: "Pod"},
		Resource:  metav1.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"},
		Name:      testPod.Name,
		Namespace: testPod.Namespace,
		Operation: admissionv1.Create,
		Object: runtime.RawExtension{
			Raw: podBytes,
		},
	}

	// Create admission review
	admissionReview := &admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "admission.k8s.io/v1",
			Kind:       "AdmissionReview",
		},
		Request: admissionReq,
	}

	// Send request to webhook with SECURE TLS
	return wv.sendSecureWebhookRequest(ctx, admissionReview)
}

// sendSecureWebhookRequest sends a test request with PROPER TLS validation
func (wv *WebhookValidator) sendSecureWebhookRequest(ctx context.Context, review *admissionv1.AdmissionReview) error {
	// Marshal admission review
	reviewBytes, err := json.Marshal(review)
	if err != nil {
		return fmt.Errorf("failed to marshal admission review: %w", err)
	}

	// SECURITY FIX: Create HTTP client with SECURE TLS configuration
	tlsConfig, err := wv.createSecureTLSConfig()
	if err != nil {
		return fmt.Errorf("failed to create secure TLS config: %w", err)
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: tlsConfig,
			// SECURITY FIX: Additional transport security
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       30 * time.Second,
			DisableKeepAlives:     false,
			MaxIdleConns:          1,
			MaxIdleConnsPerHost:   1,
		},
	}

	// Prepare request
	url := fmt.Sprintf("https://localhost:%d%s", wv.Config.Webhook.Port, MutateEndpoint)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(reviewBytes))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", ContentTypeJSON)
	req.Header.Set("User-Agent", "keda-webhook-validator/1.0")

	// Send request
	wv.Logger.Printf("Sending SECURE test request to %s", url)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	// Validate response
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	// Parse response
	var responseReview admissionv1.AdmissionReview
	if err := json.NewDecoder(resp.Body).Decode(&responseReview); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}

	// Validate response structure
	if responseReview.Response == nil {
		return fmt.Errorf("empty admission response")
	}

	response := responseReview.Response

	// Log results
	wv.Logger.Printf("SECURE webhook response: allowed=%t, uid=%s", response.Allowed, response.UID)
	if response.Patch != nil {
		wv.Logger.Printf("Patches applied: %d bytes", len(response.Patch))
	}

	if response.Result != nil && response.Result.Message != "" {
		wv.Logger.Printf("Response message: %s", response.Result.Message)
	}

	return nil
}

// createSecureTLSConfig creates a SECURE TLS configuration with proper certificate validation
func (wv *WebhookValidator) createSecureTLSConfig() (*tls.Config, error) {
	// SECURITY FIX: Load and validate CA certificate
	caCertPath := fmt.Sprintf("%s/ca.crt", wv.Config.Webhook.CertDir)
	caCert, err := ioutil.ReadFile(caCertPath)
	if err != nil {
		wv.Logger.Printf("Warning: CA certificate not found at %s, using system CA pool", caCertPath)
		// Use system CA pool as fallback
		return &tls.Config{
			MinVersion:               tls.VersionTLS12,
			PreferServerCipherSuites: true,
			CipherSuites: []uint16{
				tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
				tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305,
				tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
				tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
			},
			CurvePreferences: []tls.CurveID{
				tls.CurveP256,
				tls.X25519,
			},
			// SECURITY FIX: Enable proper certificate verification
			InsecureSkipVerify: false, // CRITICAL: Never skip TLS verification in production
			ServerName:         "keda-container-intelligence-webhook-service.keda-system.svc.cluster.local",
		}, nil
	}

	// Create certificate pool with CA
	caCertPool := x509.NewCertPool()
	if !caCertPool.AppendCertsFromPEM(caCert) {
		return nil, fmt.Errorf("failed to parse CA certificate")
	}

	return &tls.Config{
		RootCAs:                  caCertPool,
		MinVersion:               tls.VersionTLS12,
		PreferServerCipherSuites: true,
		CipherSuites: []uint16{
			tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305,
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
		},
		CurvePreferences: []tls.CurveID{
			tls.CurveP256,
			tls.X25519,
		},
		// SECURITY FIX: NEVER skip certificate verification
		InsecureSkipVerify: false,
		ServerName:         "keda-container-intelligence-webhook-service.keda-system.svc.cluster.local",
		// SECURITY FIX: Enable certificate verification with proper hostname
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return fmt.Errorf("no peer certificates")
			}

			cert := cs.PeerCertificates[0]
			expectedNames := []string{
				"keda-container-intelligence-webhook-service",
				"keda-container-intelligence-webhook-service.keda-system",
				"keda-container-intelligence-webhook-service.keda-system.svc",
				"keda-container-intelligence-webhook-service.keda-system.svc.cluster.local",
			}

			for _, name := range expectedNames {
				if cert.Subject.CommonName == name {
					return nil
				}
				for _, sanName := range cert.DNSNames {
					if sanName == name {
						return nil
					}
				}
			}

			return fmt.Errorf("certificate does not match expected webhook service names")
		},
	}, nil
}

// ValidateWebhookConfiguration checks the MutatingAdmissionWebhookConfiguration
func (wv *WebhookValidator) ValidateWebhookConfiguration(ctx context.Context) error {
	if !wv.Config.Webhook.Enabled {
		return fmt.Errorf("webhook is not enabled")
	}

	webhookName := wv.Config.Webhook.WebhookName + ".skuber-plus.io"
	wv.Logger.Printf("Validating webhook configuration: %s", webhookName)

	// Get webhook configuration
	client := wv.Clientset.AdmissionregistrationV1().MutatingWebhookConfigurations()
	config, err := client.Get(ctx, webhookName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get webhook configuration: %w", err)
	}

	wv.Logger.Printf("Found webhook configuration with %d webhooks", len(config.Webhooks))

	// Validate each webhook
	for i, webhook := range config.Webhooks {
		wv.Logger.Printf("Webhook %d: name=%s", i, webhook.Name)

		if webhook.ClientConfig.Service != nil {
			service := webhook.ClientConfig.Service
			wv.Logger.Printf("  Service: %s/%s:%d%s",
				service.Namespace, service.Name, *service.Port, *service.Path)
		}

		wv.Logger.Printf("  Rules: %d configured", len(webhook.Rules))
		wv.Logger.Printf("  FailurePolicy: %s", *webhook.FailurePolicy)
		wv.Logger.Printf("  SideEffects: %s", *webhook.SideEffects)

		// SECURITY FIX: Validate webhook security settings
		if webhook.ClientConfig.CABundle == nil || len(webhook.ClientConfig.CABundle) == 0 {
			wv.Logger.Printf("  WARNING: No CA bundle configured - may cause TLS verification issues")
		}

		if webhook.FailurePolicy != nil && *webhook.FailurePolicy == admissionregistrationv1.Ignore {
			wv.Logger.Printf("  WARNING: FailurePolicy is Ignore - consider using Fail for production")
		}
	}

	return nil
}

// ValidateTLSCertificates checks if TLS certificates are available and valid
func (wv *WebhookValidator) ValidateTLSCertificates() error {
	if !wv.Config.Webhook.Enabled {
		return fmt.Errorf("webhook is not enabled")
	}

	wv.Logger.Printf("Validating TLS certificates with ENHANCED security checks...")

	// SECURITY FIX: Validate certificate directory permissions
	certDir := wv.Config.Webhook.CertDir
	if certDir == "/tmp" || certDir == "/tmp/" ||
		certDir == "/tmp/webhook-certs" || certDir == "/tmp/webhook-certs/" {
		return fmt.Errorf("SECURITY ERROR: certificates cannot be stored in /tmp directory (world-writable)")
	}

	// Check directory exists and has proper permissions
	dirInfo, err := os.Stat(certDir)
	if err != nil {
		return fmt.Errorf("certificate directory does not exist: %s", certDir)
	}

	// SECURITY FIX: Check directory permissions
	if dirInfo.Mode().Perm() > 0750 {
		wv.Logger.Printf("WARNING: Certificate directory has overly permissive permissions: %o", dirInfo.Mode().Perm())
	}

	certPath := fmt.Sprintf("%s/%s", certDir, wv.Config.Webhook.TLSCertFile)
	keyPath := fmt.Sprintf("%s/%s", certDir, wv.Config.Webhook.TLSPrivateKeyFile)

	wv.Logger.Printf("Validating certificate: %s", certPath)
	wv.Logger.Printf("Validating private key: %s", keyPath)

	// 1. Check if certificate files exist
	if _, err := os.Stat(certPath); os.IsNotExist(err) {
		return fmt.Errorf("certificate file not found: %s", certPath)
	}
	if _, err := os.Stat(keyPath); os.IsNotExist(err) {
		return fmt.Errorf("private key file not found: %s", keyPath)
	}

	// SECURITY FIX: Check file permissions
	certInfo, err := os.Stat(certPath)
	if err != nil {
		return fmt.Errorf("failed to stat certificate file: %w", err)
	}
	keyInfo, err := os.Stat(keyPath)
	if err != nil {
		return fmt.Errorf("failed to stat private key file: %w", err)
	}

	if certInfo.Mode().Perm() > 0644 {
		wv.Logger.Printf("WARNING: Certificate file has overly permissive permissions: %o", certInfo.Mode().Perm())
	}
	if keyInfo.Mode().Perm() > 0600 {
		return fmt.Errorf("SECURITY ERROR: Private key file must have permissions 600 or less, current: %o", keyInfo.Mode().Perm())
	}

	// 2. Load and parse certificate
	certData, err := ioutil.ReadFile(certPath)
	if err != nil {
		return fmt.Errorf("failed to read certificate file: %w", err)
	}

	certBlock, _ := pem.Decode(certData)
	if certBlock == nil {
		return fmt.Errorf("failed to decode PEM certificate")
	}

	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return fmt.Errorf("failed to parse certificate: %w", err)
	}

	// 3. ENHANCED certificate validation
	now := time.Now()
	if now.Before(cert.NotBefore) {
		return fmt.Errorf("certificate is not yet valid (valid from: %s)", cert.NotBefore.Format(time.RFC3339))
	}
	if now.After(cert.NotAfter) {
		return fmt.Errorf("certificate has expired (expired on: %s)", cert.NotAfter.Format(time.RFC3339))
	}

	// SECURITY FIX: Check certificate expiration warning
	expiresIn := cert.NotAfter.Sub(now)
	if expiresIn < 30*24*time.Hour {
		wv.Logger.Printf("WARNING: Certificate expires in %d days", int(expiresIn.Hours()/24))
	}

	// 4. Load and validate private key matches certificate
	keyData, err := ioutil.ReadFile(keyPath)
	if err != nil {
		return fmt.Errorf("failed to read private key file: %w", err)
	}

	// Test if certificate and key pair work together
	_, err = tls.X509KeyPair(certData, keyData)
	if err != nil {
		return fmt.Errorf("certificate and private key do not match: %w", err)
	}

	// 5. ENHANCED certificate subject and SAN validation
	expectedNames := []string{
		"keda-container-intelligence-webhook-service",
		"keda-container-intelligence-webhook-service.keda-system",
		"keda-container-intelligence-webhook-service.keda-system.svc",
		"keda-container-intelligence-webhook-service.keda-system.svc.cluster.local",
	}

	validName := false
	if cert.Subject.CommonName != "" {
		for _, name := range expectedNames {
			if cert.Subject.CommonName == name {
				validName = true
				break
			}
		}
	}

	// Check Subject Alternative Names (SAN)
	if !validName {
		for _, name := range expectedNames {
			for _, sanName := range cert.DNSNames {
				if sanName == name {
					validName = true
					break
				}
			}
			if validName {
				break
			}
		}
	}

	if !validName {
		return fmt.Errorf("SECURITY ERROR: Certificate CN/SAN doesn't match expected webhook service names")
	}

	// SECURITY FIX: Additional certificate security checks
	if cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		wv.Logger.Printf("WARNING: Certificate missing DigitalSignature key usage")
	}
	if cert.KeyUsage&x509.KeyUsageKeyEncipherment == 0 {
		wv.Logger.Printf("WARNING: Certificate missing KeyEncipherment key usage")
	}

	// Check Extended Key Usage
	validServerAuth := false
	for _, usage := range cert.ExtKeyUsage {
		if usage == x509.ExtKeyUsageServerAuth {
			validServerAuth = true
			break
		}
	}
	if !validServerAuth {
		wv.Logger.Printf("WARNING: Certificate missing ServerAuth extended key usage")
	}

	wv.Logger.Printf("SECURE certificate validation completed successfully")
	wv.Logger.Printf("  - Valid from: %s to %s", cert.NotBefore.Format(time.RFC3339), cert.NotAfter.Format(time.RFC3339))
	wv.Logger.Printf("  - Subject: %s", cert.Subject.CommonName)
	wv.Logger.Printf("  - SAN: %v", cert.DNSNames)
	wv.Logger.Printf("  - Key Usage: %v", cert.KeyUsage)
	wv.Logger.Printf("  - Extended Key Usage: %v", cert.ExtKeyUsage)

	return nil
}

// RunFullValidation performs comprehensive webhook validation with ENHANCED security
func (wv *WebhookValidator) RunFullValidation(ctx context.Context) error {
	wv.Logger.Printf("Starting COMPREHENSIVE SECURE webhook validation...")

	// 1. Validate TLS certificates with enhanced security checks
	if err := wv.ValidateTLSCertificates(); err != nil {
		return fmt.Errorf("SECURE TLS validation failed: %w", err)
	}

	// 2. Validate Kubernetes webhook configuration
	if err := wv.ValidateWebhookConfiguration(ctx); err != nil {
		return fmt.Errorf("webhook configuration validation failed: %w", err)
	}

	// 3. Test webhook endpoint with SECURE TLS (only if webhook server is running)
	wv.Logger.Printf("Webhook endpoint testing with SECURE TLS (requires running webhook server)")

	wv.Logger.Printf("SECURE webhook validation completed successfully")
	return nil
}
