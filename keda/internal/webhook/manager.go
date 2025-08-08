// internal/webhook/manager.go - Webhook lifecycle management

package webhook

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io/ioutil"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"time"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"

	"github.com/wondermove/keda-mcp-server/internal/config"
)

// Manager handles webhook lifecycle management including registration and certificates
type Manager struct {
	Config    *config.Config
	Clientset kubernetes.Interface
	Logger    *log.Logger
	Server    *WebhookServer
}

// NewManager creates a new webhook manager
func NewManager(cfg *config.Config, clientset kubernetes.Interface) (*Manager, error) {
	logger := log.New(log.Writer(), "[WEBHOOK-MGR] ", log.LstdFlags|log.Lshortfile)

	// Create webhook server
	server, err := NewWebhookServer(cfg, clientset)
	if err != nil {
		return nil, fmt.Errorf("failed to create webhook server: %w", err)
	}

	return &Manager{
		Config:    cfg,
		Clientset: clientset,
		Logger:    logger,
		Server:    server,
	}, nil
}

// Start starts the webhook manager and server
func (m *Manager) Start(ctx context.Context) error {
	if !m.Config.Webhook.Enabled {
		m.Logger.Println("Webhook is disabled, skipping start")
		return nil
	}

	m.Logger.Println("Starting webhook manager...")

	// 1. Ensure TLS certificates exist
	if err := m.ensureTLSCertificates(ctx); err != nil {
		return fmt.Errorf("failed to ensure TLS certificates: %w", err)
	}

	// 2. Register MutatingAdmissionWebhook
	if err := m.registerMutatingAdmissionWebhook(ctx); err != nil {
		return fmt.Errorf("failed to register webhook: %w", err)
	}

	// 3. Start webhook server in goroutine
	go func() {
		if err := m.Server.Start(); err != nil && err != http.ErrServerClosed {
			m.Logger.Printf("Webhook server error: %v", err)
		}
	}()

	m.Logger.Println("Webhook manager started successfully")
	return nil
}

// Stop stops the webhook manager and cleans up resources
func (m *Manager) Stop(ctx context.Context) error {
	if !m.Config.Webhook.Enabled {
		return nil
	}

	m.Logger.Println("Stopping webhook manager...")

	// 1. Stop webhook server
	if m.Server != nil {
		if err := m.Server.Stop(ctx); err != nil {
			m.Logger.Printf("Failed to stop webhook server: %v", err)
		}
	}

	// 2. Cleanup webhook registration (optional - for development)
	// In production, webhook registration should persist
	// m.unregisterMutatingAdmissionWebhook(ctx)

	m.Logger.Println("Webhook manager stopped")
	return nil
}

// ensureTLSCertificates ensures TLS certificates exist for the webhook
func (m *Manager) ensureTLSCertificates(ctx context.Context) error {
	m.Logger.Printf("Ensuring TLS certificates exist at: %s", m.Config.Webhook.CertDir)

	certPath := fmt.Sprintf("%s/%s", m.Config.Webhook.CertDir, m.Config.Webhook.TLSCertFile)
	keyPath := fmt.Sprintf("%s/%s", m.Config.Webhook.CertDir, m.Config.Webhook.TLSPrivateKeyFile)

	// 1. Create certificate directory if it doesn't exist
	if err := os.MkdirAll(m.Config.Webhook.CertDir, 0755); err != nil {
		return fmt.Errorf("failed to create certificate directory: %w", err)
	}

	// 2. Check if certificates already exist and are valid
	if m.certificatesExistAndValid(certPath, keyPath) {
		m.Logger.Printf("Valid TLS certificates already exist")
		return nil
	}

	// 3. Generate new self-signed certificates
	m.Logger.Printf("Generating self-signed TLS certificates...")
	return m.generateSelfSignedCertificates(certPath, keyPath)
}

// certificatesExistAndValid checks if certificates exist and are still valid
func (m *Manager) certificatesExistAndValid(certPath, keyPath string) bool {
	// Check if files exist
	if _, err := os.Stat(certPath); os.IsNotExist(err) {
		return false
	}
	if _, err := os.Stat(keyPath); os.IsNotExist(err) {
		return false
	}

	// Test if certificate and key work together
	_, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		m.Logger.Printf("Existing certificate/key pair invalid: %v", err)
		return false
	}

	// Load and parse certificate to check expiration
	certData, err := ioutil.ReadFile(certPath)
	if err != nil {
		m.Logger.Printf("Failed to read existing certificate: %v", err)
		return false
	}

	// Parse certificate to check expiration
	certBlock, _ := pem.Decode(certData)
	if certBlock == nil {
		m.Logger.Printf("Failed to decode existing certificate")
		return false
	}

	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		m.Logger.Printf("Failed to parse existing certificate: %v", err)
		return false
	}

	// Check if certificate will expire within 30 days
	thirtyDaysFromNow := time.Now().AddDate(0, 0, 30)
	if cert.NotAfter.Before(thirtyDaysFromNow) {
		m.Logger.Printf("Certificate expires soon (%s), regenerating", cert.NotAfter.Format(time.RFC3339))
		return false
	}

	return true
}

// generateSelfSignedCertificates generates self-signed TLS certificates
func (m *Manager) generateSelfSignedCertificates(certPath, keyPath string) error {
	// Generate private key
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return fmt.Errorf("failed to generate private key: %w", err)
	}

	// Create certificate template
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization: []string{"KEDA Container Intelligence Webhook"},
			CommonName:   "keda-container-intelligence-webhook-service.keda-system.svc",
		},
		NotBefore:   time.Now(),
		NotAfter:    time.Now().AddDate(1, 0, 0), // Valid for 1 year
		KeyUsage:    x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames: []string{
			"keda-container-intelligence-webhook-service",
			"keda-container-intelligence-webhook-service.keda-system",
			"keda-container-intelligence-webhook-service.keda-system.svc",
			"keda-container-intelligence-webhook-service.keda-system.svc.cluster.local",
			"localhost",
		},
	}

	// Generate certificate
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return fmt.Errorf("failed to create certificate: %w", err)
	}

	// Save certificate to file
	certOut, err := os.Create(certPath)
	if err != nil {
		return fmt.Errorf("failed to create certificate file: %w", err)
	}
	defer certOut.Close()

	if err := pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: certDER}); err != nil {
		return fmt.Errorf("failed to write certificate: %w", err)
	}

	// Save private key to file
	keyOut, err := os.Create(keyPath)
	if err != nil {
		return fmt.Errorf("failed to create private key file: %w", err)
	}
	defer keyOut.Close()

	privateKeyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return fmt.Errorf("failed to marshal private key: %w", err)
	}

	if err := pem.Encode(keyOut, &pem.Block{Type: "PRIVATE KEY", Bytes: privateKeyDER}); err != nil {
		return fmt.Errorf("failed to write private key: %w", err)
	}

	// Set appropriate file permissions
	if err := os.Chmod(certPath, 0644); err != nil {
		m.Logger.Printf("Warning: failed to set certificate file permissions: %v", err)
	}
	if err := os.Chmod(keyPath, 0600); err != nil {
		m.Logger.Printf("Warning: failed to set private key file permissions: %v", err)
	}

	m.Logger.Printf("Successfully generated self-signed TLS certificates")
	m.Logger.Printf("  Certificate: %s", certPath)
	m.Logger.Printf("  Private key: %s", keyPath)
	m.Logger.Printf("  Valid until: %s", template.NotAfter.Format(time.RFC3339))

	return nil
}

// registerMutatingAdmissionWebhook registers the mutating admission webhook
func (m *Manager) registerMutatingAdmissionWebhook(ctx context.Context) error {
	webhookName := m.Config.Webhook.WebhookName + ".skuber-plus.io"

	m.Logger.Printf("Registering MutatingAdmissionWebhook: %s", webhookName)

	// Define webhook configuration
	failurePolicy := admissionregistrationv1.FailurePolicyType(m.Config.Webhook.FailurePolicy)
	sideEffects := admissionregistrationv1.SideEffectClassNone
	admissionReviewVersions := []string{"v1", "v1beta1"}

	// Path for the webhook endpoint
	path := MutateEndpoint

	// Service reference
	serviceName := m.Config.Webhook.WebhookName + "-service"
	serviceNamespace := m.Config.Webhook.WebhookNamespace
	servicePort := int32(m.Config.Webhook.Port)

	webhook := &admissionregistrationv1.MutatingWebhook{
		Name: webhookName,
		ClientConfig: admissionregistrationv1.WebhookClientConfig{
			Service: &admissionregistrationv1.ServiceReference{
				Name:      serviceName,
				Namespace: serviceNamespace,
				Path:      &path,
				Port:      &servicePort,
			},
			// CABundle will be populated by cert-manager or external process
		},
		Rules: []admissionregistrationv1.RuleWithOperations{
			{
				Operations: []admissionregistrationv1.OperationType{
					admissionregistrationv1.Create,
				},
				Rule: admissionregistrationv1.Rule{
					APIGroups:   []string{""},
					APIVersions: []string{"v1"},
					Resources:   []string{"pods"},
				},
			},
		},
		NamespaceSelector: &metav1.LabelSelector{
			// Only process pods with specific labels or in specific namespaces
			MatchExpressions: []metav1.LabelSelectorRequirement{
				{
					Key:      "name",
					Operator: metav1.LabelSelectorOpNotIn,
					Values:   []string{"kube-system", "kube-public", "kube-node-lease"},
				},
			},
		},
		ObjectSelector: &metav1.LabelSelector{
			// Target pods with graceful-termination annotation or KEDA labels
			MatchExpressions: []metav1.LabelSelectorRequirement{
				{
					Key:      "scaling-type",
					Operator: metav1.LabelSelectorOpIn,
					Values:   []string{"zero-scaling"},
				},
			},
		},
		FailurePolicy:           &failurePolicy,
		SideEffects:             &sideEffects,
		AdmissionReviewVersions: admissionReviewVersions,
	}

	mutatingConfig := &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{
			Name: webhookName,
			Labels: map[string]string{
				"app":     "skuber-plus-webhook",
				"version": "v1.0.0",
			},
		},
		Webhooks: []admissionregistrationv1.MutatingWebhook{*webhook},
	}

	// Create or update the webhook configuration
	client := m.Clientset.AdmissionregistrationV1().MutatingWebhookConfigurations()

	// Try to get existing configuration
	existing, err := client.Get(ctx, webhookName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			// Create new webhook configuration
			_, err = client.Create(ctx, mutatingConfig, metav1.CreateOptions{})
			if err != nil {
				return fmt.Errorf("failed to create MutatingAdmissionWebhookConfiguration: %w", err)
			}
			m.Logger.Printf("Created MutatingAdmissionWebhookConfiguration: %s", webhookName)
		} else {
			return fmt.Errorf("failed to get existing webhook configuration: %w", err)
		}
	} else {
		// Update existing configuration
		existing.Webhooks = mutatingConfig.Webhooks
		_, err = client.Update(ctx, existing, metav1.UpdateOptions{})
		if err != nil {
			return fmt.Errorf("failed to update MutatingAdmissionWebhookConfiguration: %w", err)
		}
		m.Logger.Printf("Updated MutatingAdmissionWebhookConfiguration: %s", webhookName)
	}

	return nil
}

// unregisterMutatingAdmissionWebhook removes the webhook configuration
func (m *Manager) unregisterMutatingAdmissionWebhook(ctx context.Context) error {
	webhookName := m.Config.Webhook.WebhookName + ".skuber-plus.io"

	m.Logger.Printf("Unregistering MutatingAdmissionWebhook: %s", webhookName)

	client := m.Clientset.AdmissionregistrationV1().MutatingWebhookConfigurations()

	err := client.Delete(ctx, webhookName, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("failed to delete MutatingAdmissionWebhookConfiguration: %w", err)
	}

	m.Logger.Printf("Unregistered MutatingAdmissionWebhook: %s", webhookName)
	return nil
}

// createWebhookService creates a Service for the webhook
func (m *Manager) createWebhookService(ctx context.Context) error {
	serviceName := m.Config.Webhook.WebhookName + "-service"
	serviceNamespace := m.Config.Webhook.WebhookNamespace

	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      serviceName,
			Namespace: serviceNamespace,
			Labels: map[string]string{
				"app": "skuber-plus-webhook",
			},
		},
		Spec: corev1.ServiceSpec{
			Type: corev1.ServiceTypeClusterIP,
			Ports: []corev1.ServicePort{
				{
					Port:       int32(m.Config.Webhook.Port),
					TargetPort: intstr.FromInt(m.Config.Webhook.Port),
					Protocol:   corev1.ProtocolTCP,
					Name:       "webhook",
				},
			},
			Selector: map[string]string{
				"app": "skuber-plus-webhook",
			},
		},
	}

	client := m.Clientset.CoreV1().Services(serviceNamespace)

	// Try to get existing service
	_, err := client.Get(ctx, serviceName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			// Create new service
			_, err = client.Create(ctx, service, metav1.CreateOptions{})
			if err != nil {
				return fmt.Errorf("failed to create webhook service: %w", err)
			}
			m.Logger.Printf("Created webhook service: %s/%s", serviceNamespace, serviceName)
		} else {
			return fmt.Errorf("failed to get existing webhook service: %w", err)
		}
	}

	return nil
}

// ValidateConfiguration validates webhook configuration
func (m *Manager) ValidateConfiguration() error {
	cfg := m.Config.Webhook

	if !cfg.Enabled {
		return nil
	}

	// Validate required fields
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return fmt.Errorf("invalid webhook port: %d", cfg.Port)
	}

	if cfg.CertDir == "" {
		return fmt.Errorf("webhook certificate directory not specified")
	}

	if cfg.TLSCertFile == "" || cfg.TLSPrivateKeyFile == "" {
		return fmt.Errorf("TLS certificate files not specified")
	}

	if cfg.WebhookName == "" {
		return fmt.Errorf("webhook name not specified")
	}

	if cfg.WebhookNamespace == "" {
		return fmt.Errorf("webhook namespace not specified")
	}

	// Validate failure policy
	validPolicies := []string{"Ignore", "Fail"}
	valid := false
	for _, policy := range validPolicies {
		if cfg.FailurePolicy == policy {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("invalid failure policy: %s (must be Ignore or Fail)", cfg.FailurePolicy)
	}

	// Validate graceful termination settings
	grace := cfg.GracefulTermination
	if grace.TerminationGracePeriodSeconds <= 0 {
		return fmt.Errorf("invalid terminationGracePeriodSeconds: %d", grace.TerminationGracePeriodSeconds)
	}

	if grace.PreStopDelaySeconds < 0 {
		return fmt.Errorf("invalid preStopDelaySeconds: %d", grace.PreStopDelaySeconds)
	}

	if grace.AnnotationKey == "" {
		return fmt.Errorf("graceful termination annotation key not specified")
	}

	m.Logger.Println("Webhook configuration validation passed")
	return nil
}
