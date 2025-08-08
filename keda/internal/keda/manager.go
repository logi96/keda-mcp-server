// internal/keda/manager.go - KEDA management orchestrator with CA integration
// Phase 1: CA 기본 통합 + 이벤트 연동

package keda

import (
	"context"
	"fmt"
	"io/ioutil"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/wondermove/keda-mcp-server/internal/autoscaler"
	"github.com/wondermove/keda-mcp-server/internal/config"
	"github.com/wondermove/keda-mcp-server/pkg/k8s"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// Manager orchestrates KEDA operations with CA integration
type Manager struct {
	client *k8s.Client
	config *config.KEDAConfig

	installer     *Installer
	statusChecker *StatusChecker
	applier       *Applier

	// CA integration - Phase 1
	caManager *autoscaler.CAManager

	// Test tools for Docker Desktop K8s testing
	testDeploymentManager *TestDeploymentManager
	testServiceManager    *TestServiceManager
	testResourceChecker   *TestResourceChecker
	testTrafficSimulator  *TestTrafficSimulator
	testCleanupManager    *TestCleanupManager
}

// NewManager creates a new KEDA manager with CA integration
func NewManager(config *config.Config) (*Manager, error) {
	// Create Kubernetes client
	client, err := k8s.NewClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create k8s client: %w", err)
	}

	// Initialize CA Manager
	caManager := autoscaler.NewCAManager(client, "kube-system") // CA는 보통 kube-system에 설치

	manager := &Manager{
		client:        client,
		config:        &config.KEDA,
		caManager:     caManager,
		installer:     NewInstaller(client, &config.KEDA),
		statusChecker: NewStatusChecker(client, config.KEDA.Namespace),
		applier:       NewApplier(client, &config.KEDA),

		// Initialize test tools
		testDeploymentManager: NewTestDeploymentManager(client),
		testServiceManager:    NewTestServiceManager(client),
		testResourceChecker:   NewTestResourceChecker(client),
		testTrafficSimulator:  NewTestTrafficSimulator(client),
		testCleanupManager:    NewTestCleanupManager(client),
	}

	// Start CA event monitoring integration
	go manager.startCAEventIntegration()

	return manager, nil
}

// Install installs KEDA and HTTP add-on
func (m *Manager) Install(ctx context.Context, kubernetesVersion string) (*InstallResult, error) {
	return m.installer.Install(ctx, kubernetesVersion)
}

// CheckStatus checks KEDA component status
func (m *Manager) CheckStatus(ctx context.Context) (*StatusResult, error) {
	return m.statusChecker.CheckStatus(ctx)
}

// ApplyZeroScaling applies zero scaling to a deployment
func (m *Manager) ApplyZeroScaling(ctx context.Context, namespace, deployment string) (*ApplyResult, error) {
	return m.applier.ApplyZeroScaling(ctx, namespace, deployment)
}

// RemoveZeroScaling removes zero scaling from a deployment and restores original service (CRITICAL FIX)
func (m *Manager) RemoveZeroScaling(ctx context.Context, namespace, deploymentName string) (*RemoveResult, error) {
	log.Printf("🗑️ Removing zero scaling from deployment %s/%s", namespace, deploymentName)

	result := &RemoveResult{
		Namespace:  namespace,
		Deployment: deploymentName,
	}

	// 1. Delete HTTPScaledObject
	httpScaledObjectName := deploymentName + "-httpscaledobject"
	gvr := schema.GroupVersionResource{
		Group:    "http.keda.sh",
		Version:  "v1alpha1",
		Resource: "httpscaledobjects",
	}

	err := m.client.DynamicClient.Resource(gvr).Namespace(namespace).
		Delete(ctx, httpScaledObjectName, metav1.DeleteOptions{})
	if err != nil {
		if !errors.IsNotFound(err) {
			result.Success = false
			result.Message = fmt.Sprintf("Failed to delete HTTPScaledObject: %v", err)
			return result, nil
		}
		log.Printf("⚠️ HTTPScaledObject not found, continuing with service restoration")
	} else {
		result.HTTPScaledObjectDeleted = true
		log.Printf("✅ HTTPScaledObject deleted: %s/%s", namespace, httpScaledObjectName)
	}

	// 2. Find and restore related service
	deployment, err := m.client.Clientset.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to get deployment: %v", err)
		return result, nil
	}

	service, err := m.applier.findRelatedService(ctx, deployment)
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to find related service: %v", err)
		return result, nil
	}

	// 3. Restore service to original state
	if err := m.applier.RestoreServiceFromZeroResource(ctx, service); err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to restore service: %v", err)
		return result, nil
	}
	result.ServiceRestored = true

	result.Success = true
	result.Message = "Zero scaling removed successfully and service restored"
	log.Printf("✅ Zero scaling completely removed from %s/%s", namespace, deploymentName)

	return result, nil
}

// HealthCheck performs basic connectivity test
func (m *Manager) HealthCheck(ctx context.Context) error {
	return m.client.HealthCheck(ctx)
}

// CA Integration Methods - Phase 1

// InstallCA installs Cluster Autoscaler
func (m *Manager) InstallCA(ctx context.Context, cloudProvider, version string) (*autoscaler.CAInstallResult, error) {
	log.Printf("Installing CA with provider=%s version=%s", cloudProvider, version)
	return m.caManager.Install(ctx, cloudProvider, version)
}

// CheckCAStatus checks CA installation and health status
func (m *Manager) CheckCAStatus(ctx context.Context) (*autoscaler.CAStatusResult, error) {
	log.Printf("Checking CA status")
	return m.caManager.CheckStatus(ctx)
}

// ScaleNodeGroup scales a specific node group via CA
func (m *Manager) ScaleNodeGroup(ctx context.Context, req *autoscaler.CAScaleRequest) (*autoscaler.CAScaleResult, error) {
	log.Printf("Scaling node group: %+v", req)
	return m.caManager.ScaleNodeGroup(ctx, req)
}

// startCAEventIntegration integrates CA events with KEDA operations
func (m *Manager) startCAEventIntegration() {
	log.Printf("Starting CA-KEDA event integration")

	eventChan := m.caManager.GetEventChannel()

	for event := range eventChan {
		log.Printf("CA Event received: type=%s node=%s reason=%s",
			event.Type, event.NodeName, event.Reason)

		// Process CA events for KEDA integration
		switch event.Type {
		case "node_added":
			m.handleNodeAddedEvent(event)
		case "node_removed":
			m.handleNodeRemovedEvent(event)
		case "scale_up", "scale_down":
			m.handleScalingEvent(event)
		case "ca_installed":
			m.handleCAInstalledEvent(event)
		}
	}
}

// Event handlers for CA-KEDA integration
func (m *Manager) handleNodeAddedEvent(event autoscaler.CAEvent) {
	log.Printf("Processing node added event: %s", event.NodeName)

	// Future: KEDA HPA 조정, 리소스 최적화 등
	// 현재는 로깅만
}

func (m *Manager) handleNodeRemovedEvent(event autoscaler.CAEvent) {
	log.Printf("Processing node removed event: %s", event.NodeName)

	// Future: KEDA ScaledObject 조정, 안전한 스케일다운 보장 등
}

func (m *Manager) handleScalingEvent(event autoscaler.CAEvent) {
	log.Printf("Processing scaling event: %s", event.Type)

	// Future: KEDA와 CA 간의 스케일링 조율
}

func (m *Manager) handleCAInstalledEvent(event autoscaler.CAEvent) {
	log.Printf("CA installation completed, ready for integration")

	// Future: KEDA 정책과 CA 정책 동기화
}

// Test tool methods - K8s API 일관성 유지

// CreateTestDeployment creates a test deployment
func (m *Manager) CreateTestDeployment(ctx context.Context, namespace, name string, replicas int32) (*TestDeploymentResult, error) {
	return m.testDeploymentManager.CreateTestDeployment(ctx, namespace, name, replicas)
}

// CreateTestService creates a test service
func (m *Manager) CreateTestService(ctx context.Context, namespace, name, deploymentName string) (*TestServiceResult, error) {
	return m.testServiceManager.CreateTestService(ctx, namespace, name, deploymentName)
}

// CheckTestResources checks test resource status
func (m *Manager) CheckTestResources(ctx context.Context, namespace, deploymentName, serviceName string) (*TestResourceStatus, error) {
	return m.testResourceChecker.CheckResources(ctx, namespace, deploymentName, serviceName)
}

// SimulateTestTraffic simulates HTTP traffic to test service
func (m *Manager) SimulateTestTraffic(ctx context.Context, namespace, serviceName string, requestCount int) (*TestTrafficResult, error) {
	return m.testTrafficSimulator.SimulateTraffic(ctx, namespace, serviceName, requestCount)
}

// CleanupTestResources removes all test resources
func (m *Manager) CleanupTestResources(ctx context.Context, namespace string) (*TestCleanupResult, error) {
	return m.testCleanupManager.CleanupTestResources(ctx, namespace)
}

// === Webhook Management Methods ===

// WebhookCertGenerateResult represents certificate generation result
type WebhookCertGenerateResult struct {
	Success     bool              `json:"success"`
	Message     string            `json:"message"`
	Namespace   string            `json:"namespace"`
	ServiceName string            `json:"serviceName"`
	CertDir     string            `json:"certDir"`
	CertFiles   map[string]string `json:"certFiles"`
}

// WebhookDeployResult represents webhook deployment result
type WebhookDeployResult struct {
	Success           bool   `json:"success"`
	Message           string `json:"message"`
	Namespace         string `json:"namespace"`
	ServiceName       string `json:"serviceName"`
	DeploymentCreated bool   `json:"deploymentCreated"`
	ServiceCreated    bool   `json:"serviceCreated"`
	WebhookRegistered bool   `json:"webhookRegistered"`
}

// GenerateWebhookCertificates generates TLS certificates for webhook server
func (m *Manager) GenerateWebhookCertificates(ctx context.Context, namespace, serviceName, certDir string) (*WebhookCertGenerateResult, error) {
	log.Printf("Generating webhook certificates: ns=%s, service=%s, dir=%s", namespace, serviceName, certDir)

	// Ensure cert directory exists
	if err := os.MkdirAll(certDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create cert directory %s: %w", certDir, err)
	}

	// Generate CA private key
	caKeyPath := filepath.Join(certDir, "ca.key")
	caCrtPath := filepath.Join(certDir, "ca.crt")
	tlsKeyPath := filepath.Join(certDir, "tls.key")
	tlsCrtPath := filepath.Join(certDir, "tls.crt")

	// Generate CA key
	cmd := exec.Command("openssl", "genrsa", "-out", caKeyPath, "2048")
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed to generate CA key: %w", err)
	}

	// Generate CA certificate
	caConfPath := filepath.Join(certDir, "ca.conf")
	caConf := `[req]
distinguished_name = req_distinguished_name
x509_extensions = v3_ca
prompt = no

[req_distinguished_name]
CN = KEDA Webhook CA

[v3_ca]
basicConstraints = CA:TRUE
keyUsage = digitalSignature,keyEncipherment,keyCertSign`

	if err := os.WriteFile(caConfPath, []byte(caConf), 0644); err != nil {
		return nil, fmt.Errorf("failed to write CA config: %w", err)
	}

	cmd = exec.Command("openssl", "req", "-new", "-x509", "-days", "365", "-key", caKeyPath, "-out", caCrtPath, "-config", caConfPath)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed to generate CA certificate: %w", err)
	}

	// Generate server key
	cmd = exec.Command("openssl", "genrsa", "-out", tlsKeyPath, "2048")
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed to generate server key: %w", err)
	}

	// Generate server certificate
	serverConfPath := filepath.Join(certDir, "server.conf")
	serverConf := fmt.Sprintf(`[req]
distinguished_name = req_distinguished_name
req_extensions = v3_req
prompt = no

[req_distinguished_name]
CN = %s.%s.svc

[v3_req]
basicConstraints = CA:FALSE
keyUsage = digitalSignature,keyEncipherment
subjectAltName = @alt_names

[alt_names]
DNS.1 = %s
DNS.2 = %s.%s  
DNS.3 = %s.%s.svc
DNS.4 = %s.%s.svc.cluster.local
IP.1 = 127.0.0.1`, serviceName, namespace, serviceName, serviceName, namespace, serviceName, namespace, serviceName, namespace)

	if err := os.WriteFile(serverConfPath, []byte(serverConf), 0644); err != nil {
		return nil, fmt.Errorf("failed to write server config: %w", err)
	}

	serverCsrPath := filepath.Join(certDir, "server.csr")
	cmd = exec.Command("openssl", "req", "-new", "-key", tlsKeyPath, "-out", serverCsrPath, "-config", serverConfPath)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed to generate server CSR: %w", err)
	}

	cmd = exec.Command("openssl", "x509", "-req", "-in", serverCsrPath, "-CA", caCrtPath, "-CAkey", caKeyPath, "-CAcreateserial", "-out", tlsCrtPath, "-days", "365", "-extensions", "v3_req", "-extfile", serverConfPath)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed to generate server certificate: %w", err)
	}

	result := &WebhookCertGenerateResult{
		Success:     true,
		Message:     "TLS certificates generated successfully",
		Namespace:   namespace,
		ServiceName: serviceName,
		CertDir:     certDir,
		CertFiles: map[string]string{
			"ca.crt":  caCrtPath,
			"ca.key":  caKeyPath,
			"tls.crt": tlsCrtPath,
			"tls.key": tlsKeyPath,
		},
	}

	log.Printf("✅ Webhook certificates generated successfully in %s", certDir)
	return result, nil
}

// DeployWebhookServer deploys webhook server and registers MutatingAdmissionWebhook
func (m *Manager) DeployWebhookServer(ctx context.Context, namespace, serviceName, image string, port int32) (*WebhookDeployResult, error) {
	log.Printf("Deploying webhook server: ns=%s, service=%s, image=%s, port=%d", namespace, serviceName, image, port)

	result := &WebhookDeployResult{
		Success:           false,
		Message:           "Webhook deployment initiated (implementation pending)",
		Namespace:         namespace,
		ServiceName:       serviceName,
		DeploymentCreated: false,
		ServiceCreated:    false,
		WebhookRegistered: false,
	}

	log.Printf("🔍 DEBUG: DeployWebhookServer started - initial result: %+v", result)

	// Step 1: Create TLS Secret from certificates
	log.Printf("🔍 DEBUG: Starting Step 1 - createTLSSecret")
	if err := m.createTLSSecret(ctx, namespace, serviceName); err != nil {
		result.Message = fmt.Sprintf("Failed to create TLS secret: %v", err)
		log.Printf("❌ DEBUG: Step 1 failed - %v", err)
		return result, err
	}
	log.Printf("✅ DEBUG: Step 1 completed - TLS Secret created successfully")

	// Step 2: Create RBAC (ClusterRole + ClusterRoleBinding)
	if err := m.createWebhookRBAC(ctx, namespace, serviceName); err != nil {
		result.Message = fmt.Sprintf("Failed to create RBAC: %v", err)
		return result, err
	}
	log.Printf("✅ RBAC created successfully")

	// Step 3: Create Webhook Server Deployment
	if err := m.createWebhookDeployment(ctx, namespace, serviceName, image, port); err != nil {
		result.Message = fmt.Sprintf("Failed to create deployment: %v", err)
		return result, err
	}
	result.DeploymentCreated = true
	log.Printf("✅ Webhook Deployment created successfully")

	// Step 4: Create Service
	if err := m.createWebhookService(ctx, namespace, serviceName, port); err != nil {
		result.Message = fmt.Sprintf("Failed to create service: %v", err)
		return result, err
	}
	result.ServiceCreated = true
	log.Printf("✅ Webhook Service created successfully")

	// Step 5: Update MutatingAdmissionWebhook with CA Bundle
	if err := m.updateMutatingAdmissionWebhook(ctx, namespace, serviceName); err != nil {
		result.Message = fmt.Sprintf("Failed to update MutatingAdmissionWebhook: %v", err)
		return result, err
	}
	result.WebhookRegistered = true
	log.Printf("✅ MutatingAdmissionWebhook updated successfully")

	result.Success = true
	result.Message = "Container Intelligence Webhook deployed successfully"
	log.Printf("🎉 Webhook deployment completed successfully")

	return result, nil
}

// createTLSSecret creates a TLS secret from certificate files
func (m *Manager) createTLSSecret(ctx context.Context, namespace, serviceName string) error {
	secretName := serviceName + "-tls"
	certDir := "/Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda/certs"

	// Read certificate files
	tlsCrt, err := ioutil.ReadFile(filepath.Join(certDir, "tls.crt"))
	if err != nil {
		return fmt.Errorf("failed to read tls.crt: %w", err)
	}

	tlsKey, err := ioutil.ReadFile(filepath.Join(certDir, "tls.key"))
	if err != nil {
		return fmt.Errorf("failed to read tls.key: %w", err)
	}

	// Create Secret
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "keda-webhook-server",
				"component": "webhook",
			},
		},
		Type: corev1.SecretTypeTLS,
		Data: map[string][]byte{
			"tls.crt": tlsCrt,
			"tls.key": tlsKey,
		},
	}

	// Create or update the secret
	_, err = m.client.Clientset.CoreV1().Secrets(namespace).Create(ctx, secret, metav1.CreateOptions{})
	if errors.IsAlreadyExists(err) {
		// Update if exists
		_, err = m.client.Clientset.CoreV1().Secrets(namespace).Update(ctx, secret, metav1.UpdateOptions{})
	}

	return err
}

// createWebhookDeployment creates webhook server deployment
func (m *Manager) createWebhookDeployment(ctx context.Context, namespace, serviceName, image string, port int32) error {
	replicas := int32(1)

	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      serviceName,
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "keda-webhook-server",
				"component": "webhook",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app":       "keda-webhook-server",
					"component": "webhook",
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app":       "keda-webhook-server",
						"component": "webhook",
					},
				},
				Spec: corev1.PodSpec{
					ServiceAccountName: serviceName,
					Containers: []corev1.Container{
						{
							Name:  "webhook-server",
							Image: image,
							Ports: []corev1.ContainerPort{
								{
									Name:          "webhook-api",
									ContainerPort: port,
									Protocol:      corev1.ProtocolTCP,
								},
							},
							Env: []corev1.EnvVar{
								{
									Name:  "WEBHOOK_ENABLED",
									Value: "true",
								},
								{
									Name:  "WEBHOOK_PORT",
									Value: fmt.Sprintf("%d", port),
								},
								{
									Name:  "WEBHOOK_CERT_DIR",
									Value: "/tmp/webhook-certs",
								},
								{
									Name:  "KEDA_NAMESPACE",
									Value: namespace,
								},
							},
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      "webhook-certs",
									MountPath: "/tmp/webhook-certs",
									ReadOnly:  true,
								},
							},
							Resources: corev1.ResourceRequirements{
								Limits: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("100m"),
									corev1.ResourceMemory: resource.MustParse("128Mi"),
								},
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("50m"),
									corev1.ResourceMemory: resource.MustParse("64Mi"),
								},
							},
						},
					},
					Volumes: []corev1.Volume{
						{
							Name: "webhook-certs",
							VolumeSource: corev1.VolumeSource{
								Secret: &corev1.SecretVolumeSource{
									SecretName: serviceName + "-tls",
								},
							},
						},
					},
				},
			},
		},
	}

	_, err := m.client.Clientset.AppsV1().Deployments(namespace).Create(ctx, deployment, metav1.CreateOptions{})
	if errors.IsAlreadyExists(err) {
		_, err = m.client.Clientset.AppsV1().Deployments(namespace).Update(ctx, deployment, metav1.UpdateOptions{})
	}

	return err
}

// createWebhookService creates webhook service
func (m *Manager) createWebhookService(ctx context.Context, namespace, serviceName string, port int32) error {
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      serviceName,
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "keda-webhook-server",
				"component": "webhook",
			},
		},
		Spec: corev1.ServiceSpec{
			Type: corev1.ServiceTypeClusterIP,
			Ports: []corev1.ServicePort{
				{
					Name:       "webhook-api",
					Port:       443,
					TargetPort: intstr.FromInt(int(port)),
					Protocol:   corev1.ProtocolTCP,
				},
			},
			Selector: map[string]string{
				"app":       "keda-webhook-server",
				"component": "webhook",
			},
		},
	}

	_, err := m.client.Clientset.CoreV1().Services(namespace).Create(ctx, service, metav1.CreateOptions{})
	if errors.IsAlreadyExists(err) {
		_, err = m.client.Clientset.CoreV1().Services(namespace).Update(ctx, service, metav1.UpdateOptions{})
	}

	return err
}

// updateMutatingAdmissionWebhook updates the MutatingAdmissionWebhook with CA bundle
func (m *Manager) updateMutatingAdmissionWebhook(ctx context.Context, namespace, serviceName string) error {
	// Read CA certificate
	certDir := "/Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda/certs"
	caCrt, err := ioutil.ReadFile(filepath.Join(certDir, "ca.crt"))
	if err != nil {
		return fmt.Errorf("failed to read ca.crt: %w", err)
	}

	webhookConfigName := "keda-container-intelligence-webhook.skuber-plus.io"

	// Get existing webhook configuration
	webhook, err := m.client.Clientset.AdmissionregistrationV1().MutatingWebhookConfigurations().Get(ctx, webhookConfigName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get MutatingAdmissionWebhook: %w", err)
	}

	// Update webhook with proper service and CA bundle
	failurePolicy := admissionregistrationv1.Ignore
	sideEffects := admissionregistrationv1.SideEffectClassNone

	webhook.Webhooks[0].ClientConfig.Service = &admissionregistrationv1.ServiceReference{
		Name:      serviceName,
		Namespace: namespace,
		Path:      stringPtr("/mutate"),
	}
	webhook.Webhooks[0].ClientConfig.CABundle = caCrt
	webhook.Webhooks[0].FailurePolicy = &failurePolicy
	webhook.Webhooks[0].SideEffects = &sideEffects

	_, err = m.client.Clientset.AdmissionregistrationV1().MutatingWebhookConfigurations().Update(ctx, webhook, metav1.UpdateOptions{})
	return err
}

// createWebhookRBAC creates RBAC resources for webhook server
func (m *Manager) createWebhookRBAC(ctx context.Context, namespace, serviceName string) error {
	log.Printf("Creating RBAC for webhook server: %s/%s", namespace, serviceName)

	serviceAccountName := "keda-container-intelligence-webhook"
	clusterRoleName := "keda-container-intelligence-webhook"
	clusterRoleBindingName := "keda-container-intelligence-webhook"

	// 1. Create ServiceAccount
	serviceAccount := &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      serviceAccountName,
			Namespace: namespace,
			Labels: map[string]string{
				"app":       "keda-container-intelligence-webhook",
				"component": "webhook",
			},
		},
	}

	_, err := m.client.Clientset.CoreV1().ServiceAccounts(namespace).Create(ctx, serviceAccount, metav1.CreateOptions{})
	if err != nil && !errors.IsAlreadyExists(err) {
		return fmt.Errorf("failed to create ServiceAccount: %w", err)
	}
	log.Printf("ServiceAccount created: %s/%s", namespace, serviceAccountName)

	// 2. Create ClusterRole with required permissions for webhook operations
	clusterRole := &rbacv1.ClusterRole{
		ObjectMeta: metav1.ObjectMeta{
			Name: clusterRoleName,
			Labels: map[string]string{
				"app":       "keda-container-intelligence-webhook",
				"component": "webhook",
			},
		},
		Rules: []rbacv1.PolicyRule{
			{
				APIGroups: []string{""},
				Resources: []string{"pods"},
				Verbs:     []string{"get", "list", "watch", "update", "patch"},
			},
			{
				APIGroups: []string{"apps"},
				Resources: []string{"deployments", "replicasets"},
				Verbs:     []string{"get", "list", "watch"},
			},
			{
				APIGroups: []string{"admissionregistration.k8s.io"},
				Resources: []string{"mutatingwebhookconfigurations"},
				Verbs:     []string{"get", "list", "watch", "create", "update", "patch"},
			},
			{
				APIGroups: []string{""},
				Resources: []string{"events"},
				Verbs:     []string{"create", "patch"},
			},
		},
	}

	_, err = m.client.Clientset.RbacV1().ClusterRoles().Create(ctx, clusterRole, metav1.CreateOptions{})
	if err != nil && !errors.IsAlreadyExists(err) {
		return fmt.Errorf("failed to create ClusterRole: %w", err)
	}
	log.Printf("ClusterRole created: %s", clusterRoleName)

	// 3. Create ClusterRoleBinding
	clusterRoleBinding := &rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name: clusterRoleBindingName,
			Labels: map[string]string{
				"app":       "keda-container-intelligence-webhook",
				"component": "webhook",
			},
		},
		RoleRef: rbacv1.RoleRef{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "ClusterRole",
			Name:     clusterRoleName,
		},
		Subjects: []rbacv1.Subject{
			{
				Kind:      "ServiceAccount",
				Name:      serviceAccountName,
				Namespace: namespace,
			},
		},
	}

	_, err = m.client.Clientset.RbacV1().ClusterRoleBindings().Create(ctx, clusterRoleBinding, metav1.CreateOptions{})
	if err != nil && !errors.IsAlreadyExists(err) {
		return fmt.Errorf("failed to create ClusterRoleBinding: %w", err)
	}
	log.Printf("ClusterRoleBinding created: %s", clusterRoleBindingName)

	log.Printf("RBAC resources created successfully for webhook server")
	return nil
}

// stringPtr returns a pointer to the given string
func stringPtr(s string) *string {
	return &s
}
