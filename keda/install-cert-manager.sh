#!/bin/bash

# Install Cert-Manager for KEDA Container Intelligence Webhook
# Provides automatic TLS certificate management

set -e

CERT_MANAGER_VERSION="v1.13.3"
NAMESPACE="cert-manager"

echo "🔒 Installing Cert-Manager for automatic TLS certificate management..."

# Check if cert-manager is already installed
if kubectl get namespace ${NAMESPACE} &> /dev/null; then
    echo "✅ Cert-Manager namespace already exists"
    
    # Check if cert-manager is actually deployed
    if kubectl get deployment -n ${NAMESPACE} cert-manager &> /dev/null; then
        echo "✅ Cert-Manager is already installed"
        CURRENT_VERSION=$(kubectl get deployment -n ${NAMESPACE} cert-manager -o jsonpath='{.spec.template.spec.containers[0].image}' | cut -d: -f2)
        echo "   Current version: ${CURRENT_VERSION}"
    else
        echo "⚠️  Namespace exists but Cert-Manager is not deployed. Installing..."
        kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/${CERT_MANAGER_VERSION}/cert-manager.yaml
    fi
else
    echo "📦 Installing Cert-Manager ${CERT_MANAGER_VERSION}..."
    
    # Install cert-manager
    kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/${CERT_MANAGER_VERSION}/cert-manager.yaml
    
    echo "⏳ Waiting for Cert-Manager to be ready..."
    kubectl wait --for=condition=Available --timeout=300s \
        deployment/cert-manager \
        deployment/cert-manager-cainjector \
        deployment/cert-manager-webhook \
        -n cert-manager
fi

echo ""
echo "🔍 Verifying Cert-Manager installation..."

# Verify cert-manager pods are running
kubectl get pods -n cert-manager

# Check CRDs are installed
echo ""
echo "📋 Checking Cert-Manager CRDs..."
kubectl get crd | grep cert-manager

echo ""
echo "✅ Cert-Manager installation verified!"

echo ""
echo "🚀 Deploying KEDA Webhook certificates..."

# Apply the certificate configuration
kubectl apply -f cert-manager-certificate.yaml

echo ""
echo "⏳ Waiting for certificate to be issued..."

# Wait for certificate to be ready
MAX_RETRIES=30
RETRY_COUNT=0

while [ ${RETRY_COUNT} -lt ${MAX_RETRIES} ]; do
    if kubectl get certificate -n keda-system keda-container-intelligence-webhook-cert -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}' | grep -q "True"; then
        echo "✅ Certificate successfully issued!"
        break
    fi
    
    echo "   Waiting for certificate... (${RETRY_COUNT}/${MAX_RETRIES})"
    sleep 10
    RETRY_COUNT=$((RETRY_COUNT + 1))
done

if [ ${RETRY_COUNT} -eq ${MAX_RETRIES} ]; then
    echo "❌ Certificate issuance timed out. Please check cert-manager logs:"
    echo "   kubectl logs -n cert-manager deployment/cert-manager"
    exit 1
fi

echo ""
echo "📊 Certificate Status:"
kubectl get certificate -n keda-system keda-container-intelligence-webhook-cert

echo ""
echo "🔐 Secret Status:"
kubectl get secret -n keda-system keda-webhook-server-cert

echo ""
echo "📝 Certificate Details:"
kubectl get certificate -n keda-system keda-container-intelligence-webhook-cert -o yaml | grep -A 10 "status:"

echo ""
echo "🎉 Cert-Manager setup complete!"
echo ""
echo "📌 Next Steps:"
echo "1. Update webhook deployment to use the new certificate secret:"
echo "   kubectl edit deployment -n keda-system keda-container-intelligence-webhook"
echo ""
echo "2. Change the volume mount to use 'keda-webhook-server-cert' secret:"
echo "   volumes:"
echo "   - name: webhook-certs"
echo "     secret:"
echo "       secretName: keda-webhook-server-cert"
echo ""
echo "3. Monitor certificate expiry:"
echo "   kubectl get certificate -n keda-system keda-container-intelligence-webhook-cert -o jsonpath='{.status.renewalTime}'"
echo ""
echo "4. View Prometheus metrics for certificate monitoring:"
echo "   kubectl port-forward -n cert-manager deployment/cert-manager 9402:9402"
echo "   curl http://localhost:9402/metrics | grep cert"
echo ""
echo "📚 Documentation:"
echo "   - Cert-Manager: https://cert-manager.io/docs/"
echo "   - Certificate Resources: https://cert-manager.io/docs/concepts/certificate/"
echo "   - Monitoring: https://cert-manager.io/docs/usage/prometheus-metrics/"