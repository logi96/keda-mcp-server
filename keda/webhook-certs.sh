#!/bin/bash
# webhook-certs.sh - Generate TLS certificates for KEDA Webhook Server

set -e

# Configuration
WEBHOOK_NAMESPACE="keda-system"
WEBHOOK_SERVICE="keda-webhook-server"
CERT_DIR="/tmp/webhook-certs"

echo "🔐 Generating TLS certificates for KEDA Webhook Server..."

# Create certificate directory
mkdir -p "$CERT_DIR"
cd "$CERT_DIR"

# Clean up existing files
rm -f *.crt *.key *.csr *.conf

# Generate CA private key
echo "📋 Step 1: Creating CA private key..."
openssl genrsa -out ca.key 2048

# Generate CA certificate
echo "📋 Step 2: Creating CA certificate..."
cat > ca.conf << EOF
[req]
distinguished_name = req_distinguished_name
x509_extensions = v3_ca
prompt = no

[req_distinguished_name]
CN = KEDA Webhook CA

[v3_ca]
basicConstraints = CA:TRUE
keyUsage = digitalSignature,keyEncipherment,keyCertSign
EOF

openssl req -new -x509 -days 365 -key ca.key -out ca.crt -config ca.conf

# Generate server private key
echo "📋 Step 3: Creating server private key..."
openssl genrsa -out tls.key 2048

# Generate server certificate signing request
echo "📋 Step 4: Creating server certificate signing request..."
cat > server.conf << EOF
[req]
distinguished_name = req_distinguished_name
req_extensions = v3_req
prompt = no

[req_distinguished_name]
CN = $WEBHOOK_SERVICE.$WEBHOOK_NAMESPACE.svc

[v3_req]
basicConstraints = CA:FALSE
keyUsage = digitalSignature,keyEncipherment
subjectAltName = @alt_names

[alt_names]
DNS.1 = $WEBHOOK_SERVICE
DNS.2 = $WEBHOOK_SERVICE.$WEBHOOK_NAMESPACE
DNS.3 = $WEBHOOK_SERVICE.$WEBHOOK_NAMESPACE.svc
DNS.4 = $WEBHOOK_SERVICE.$WEBHOOK_NAMESPACE.svc.cluster.local
IP.1 = 127.0.0.1
EOF

openssl req -new -key tls.key -out server.csr -config server.conf

# Generate server certificate
echo "📋 Step 5: Creating server certificate..."
openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial -out tls.crt -days 365 -extensions v3_req -extfile server.conf

# Verify certificates
echo "📋 Step 6: Verifying certificates..."
echo "CA Certificate:"
openssl x509 -in ca.crt -text -noout | grep -E "(Subject|Not Before|Not After)"
echo ""
echo "Server Certificate:"
openssl x509 -in tls.crt -text -noout | grep -E "(Subject|Not Before|Not After|DNS|IP)"

# Display certificate files
echo ""
echo "✅ Certificate files generated:"
ls -la "$CERT_DIR"

# Get CA bundle for Kubernetes
CA_BUNDLE=$(cat ca.crt | base64 | tr -d '\n')
echo ""
echo "🔑 CA Bundle (base64) for Kubernetes MutatingAdmissionWebhook:"
echo "$CA_BUNDLE"

echo ""
echo "💾 Certificate files are ready at: $CERT_DIR"
echo "📄 Use these files for webhook TLS configuration:"
echo "  - tls.crt: Server certificate"
echo "  - tls.key: Server private key"  
echo "  - ca.crt: CA certificate (for verification)"